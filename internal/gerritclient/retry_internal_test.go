package gerritclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

var errDial = errors.New("dial tcp: no such host")

func Test_RetryTransport(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		giveMethod   string
		giveFailures int
		// wantSentAfter is the time from the call to each send.
		wantSentAfter []time.Duration
		wantErr       bool
	}{
		{
			name:       "a GET that Gerrit answers is sent once",
			giveMethod: http.MethodGet, giveFailures: 0,
			wantSentAfter: []time.Duration{0}, wantErr: false,
		},
		{
			name:       "a GET is sent again after each failure, with a doubled wait",
			giveMethod: http.MethodGet, giveFailures: 2,
			wantSentAfter: []time.Duration{0, 250 * time.Millisecond, 750 * time.Millisecond}, wantErr: false,
		},
		{
			name:       "a GET that keeps failing returns the error after the last retry",
			giveMethod: http.MethodGet, giveFailures: 10,
			wantSentAfter: []time.Duration{0, 250 * time.Millisecond, 750 * time.Millisecond, 1750 * time.Millisecond},
			wantErr:       true,
		},
		{
			name:       "a POST that failed is not sent again",
			giveMethod: http.MethodPost, giveFailures: 1,
			wantSentAfter: []time.Duration{0}, wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				var sentAfter []time.Duration

				started := time.Now()
				transport := retryTransport{next: roundTripFunc(func(*http.Request) (*http.Response, error) {
					sentAfter = append(sentAfter, time.Since(started))

					if len(sentAfter) <= tt.giveFailures {
						return nil, errDial
					}

					return httptest.NewRecorder().Result(), nil
				})}

				req, err := http.NewRequestWithContext(t.Context(), tt.giveMethod, "http://gerrit.test/a/changes/", nil)
				require.NoError(t, err)

				resp, err := transport.RoundTrip(req)

				if resp != nil {
					require.NoError(t, resp.Body.Close())
				}

				assert.Equal(t, tt.wantSentAfter, sentAfter)

				if tt.wantErr {
					require.ErrorIs(t, err, errDial)

					return
				}

				require.NoError(t, err)
				assert.NotNil(t, resp)
			})
		})
	}
}

func Test_RetryTransport_CanceledRequest(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		sends := 0
		transport := retryTransport{next: roundTripFunc(func(*http.Request) (*http.Response, error) {
			sends++

			return nil, errDial
		})}

		ctx, cancel := context.WithTimeout(t.Context(), firstRetryDelay/2)
		defer cancel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://gerrit.test/a/changes/", nil)
		require.NoError(t, err)

		resp, err := transport.RoundTrip(req) //nolint:bodyclose // no response
		require.ErrorIs(t, err, errDial)
		assert.Nil(t, resp)
		assert.Equal(t, 1, sends, "a canceled request is not sent again")
	})
}
