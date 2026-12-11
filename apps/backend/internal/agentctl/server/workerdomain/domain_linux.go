// Package workerdomain retains the systemd and kernel identities for a protected launch.
package workerdomain

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

const unitActive = "active"

var managerIncarnation = uuid.NewString()

type domain struct {
	slice, service, group string
	identity              Boundary
	dir, events           *os.File
	stopped               bool
}

func reserve(ctx context.Context) (*domain, error) {
	name := "kandevworker" + strings.ReplaceAll(uuid.NewString(), "-", "")
	d := &domain{slice: name + ".slice", service: name + ".service"}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return nil, err
	}
	d.identity.Manager, d.identity.Boot = managerIncarnation, strings.TrimSpace(string(boot))
	if err = unitAction(ctx, "start", d.slice); err != nil {
		return nil, err
	}
	if err = d.retain(ctx); err != nil {
		d.closeFiles()
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return nil, errors.Join(err, unitAction(cleanup, "stop", d.slice))
	}
	return d, nil
}

func unitAction(ctx context.Context, action, unit string) error {
	if err := exec.CommandContext(ctx, "/usr/bin/systemctl", "--user", action, unit).Run(); err != nil {
		return fmt.Errorf("%s protected unit %s: %w", action, unit, err)
	}
	return nil
}

func properties(ctx context.Context, unit string) (map[string]string, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/systemctl", "--user", "show", "--all", "--property=LoadState,ActiveState,ControlGroup,InvocationID,KillMode", unit).Output()
	props := make(map[string]string)
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			props[key] = value
		}
	}
	if err != nil && props["LoadState"] != "not-found" {
		return nil, err
	}
	return props, nil
}

func (d *domain) retain(ctx context.Context) error {
	p, err := properties(ctx, d.slice)
	if err != nil {
		return err
	}
	group := p["ControlGroup"]
	if p["ActiveState"] != unitActive || p["InvocationID"] == "" || !filepath.IsAbs(group) || filepath.Clean(group) != group || filepath.Base(group) != d.slice {
		return errUnconfirmed
	}
	d.group, d.identity.SliceInvocation = group, p["InvocationID"]
	return d.openEvents()
}

func (d *domain) openEvents() error {
	var err error
	d.dir, err = os.Open(filepath.Join("/sys/fs/cgroup", d.group))
	if err != nil {
		return err
	}
	var fs unix.Statfs_t
	if err = unix.Fstatfs(int(d.dir.Fd()), &fs); err != nil {
		return err
	}
	if fs.Type != unix.CGROUP2_SUPER_MAGIC {
		return errUnconfirmed
	}
	fd, err := unix.Openat(int(d.dir.Fd()), "cgroup.events", unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	d.events = os.NewFile(uintptr(fd), "cgroup.events")
	var directory, events unix.Stat_t
	if err = unix.Fstat(int(d.dir.Fd()), &directory); err != nil {
		return err
	}
	if err = unix.Fstat(fd, &events); err != nil {
		return err
	}
	if events.Dev != directory.Dev {
		return errUnconfirmed
	}
	d.identity.Device, d.identity.DirectoryInode, d.identity.EventsInode = directory.Dev, directory.Ino, events.Ino
	live, err := d.populated()
	if err != nil {
		return err
	}
	if live {
		return errUnconfirmed
	}
	return nil
}

func (d *domain) command(args []string) *exec.Cmd {
	options := []string{"--user", "--pipe", "--quiet", "--wait", "--service-type=exec", "--slice=" + d.slice, "--unit=" + d.service, "--property=KillMode=control-group", "--property=TimeoutStopSec=5s", "--property=ProtectControlGroups=yes", "--property=PrivateUsers=yes", "--property=NoNewPrivileges=yes", "--property=InaccessiblePaths=/run/user/" + strconv.Itoa(os.Getuid()), "--"}
	return exec.Command("/usr/bin/systemd-run", append(options, args...)...)
}

func (d *domain) bind(ctx context.Context) error {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		p, err := properties(ctx, d.service)
		if err != nil {
			return err
		}
		switch p["ActiveState"] {
		case unitActive:
			if p["InvocationID"] == "" || p["KillMode"] != "control-group" || p["ControlGroup"] != d.group+"/"+d.service {
				return errUnconfirmed
			}
			live, err := d.populated()
			if err != nil {
				return err
			}
			if !live {
				return errUnconfirmed
			}
			d.identity.ServiceInvocation = p["InvocationID"]
			return nil
		case "failed":
			return errUnconfirmed
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// stop is called under the manager's closed, drained admission fence.
func (d *domain) stop(ctx context.Context, want Boundary) error {
	if want != d.identity || want.ServiceInvocation == "" || d.events == nil {
		return fmt.Errorf("%w: allocation identity mismatch", errUnconfirmed)
	}
	if d.stopped {
		return nil
	}
	p, err := properties(ctx, d.slice)
	if err != nil {
		return err
	}
	if p["InvocationID"] != want.SliceInvocation || p["ActiveState"] != unitActive || p["ControlGroup"] != d.group {
		return fmt.Errorf("%w: slice invocation or cgroup changed", errUnconfirmed)
	}
	if err := d.stopBoundService(ctx); err != nil {
		return err
	}
	if err := d.waitEmpty(ctx); err != nil {
		return err
	}
	d.stopped = true
	return nil
}

func (d *domain) populated() (bool, error) {
	if d.events == nil {
		return false, errUnconfirmed
	}
	var buf [1024]byte
	n, err := d.events.ReadAt(buf[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	for line := range strings.SplitSeq(string(buf[:n]), "\n") {
		switch line {
		case "populated 0":
			return false, nil
		case "populated 1":
			return true, nil
		}
	}
	return false, errUnconfirmed
}

func (d *domain) closeFiles() {
	if d.events != nil {
		_ = d.events.Close()
		d.events = nil
	}
	if d.dir != nil {
		_ = d.dir.Close()
		d.dir = nil
	}
}

func (d *domain) stopBoundService(ctx context.Context) error {
	s, err := properties(ctx, d.service)
	if err != nil {
		return err
	}
	if s["LoadState"] != "not-found" && s["ActiveState"] != "inactive" {
		if s["InvocationID"] != d.identity.ServiceInvocation || s["ControlGroup"] != d.group+"/"+d.service {
			return fmt.Errorf("%w: service identity changed (state %q)", errUnconfirmed, s["ActiveState"])
		}
		if err = unitAction(ctx, "stop", d.service); err != nil {
			return err
		}
	}
	return nil
}

func (d *domain) waitEmpty(ctx context.Context) error {
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		live, err := d.populated()
		if err != nil {
			return err
		}
		if !live {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: retained slice still populated: %w", errUnconfirmed, ctx.Err())
		case <-tick.C:
		}
	}
}
