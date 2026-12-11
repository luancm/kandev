package client

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kandev/kandev/internal/agentctl/types"
	"github.com/stretchr/testify/require"
)

func TestWriterStatusIdentityFailure(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte("{}"))
			}))
			t.Cleanup(server.Close)
			_, err := newTestControlClient(t, server).WriterStatus(t.Context(), "original", "allocation")
			require.Error(t, err)
			if status == http.StatusServiceUnavailable {
				require.NotErrorIs(t, err, types.ErrWriterIdentityUnverified)
			} else {
				require.ErrorIs(t, err, types.ErrWriterIdentityUnverified)
			}
		})
	}
}
