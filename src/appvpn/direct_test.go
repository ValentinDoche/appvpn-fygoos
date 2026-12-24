package appvpn

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestTheDateOfARetryAfterCountsFromTheAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at := time.Now().Add(time.Minute).UTC().Format(http.TimeFormat)
		client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			time.Sleep(10 * time.Second)
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {at}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		})}
		req, err := http.NewRequest(http.MethodGet, "https://vpn.example/", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = fetch(client, req, 1, time.Now); retryAfter(err) != 50*time.Second {
			t.Errorf("wait %s, %v", retryAfter(err), err)
		}
	})
}
