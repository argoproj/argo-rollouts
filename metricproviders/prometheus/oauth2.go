package prometheus

import (
	"context"
	"net/http"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

type oauth2RoundTripper struct {
	config      *clientcredentials.Config
	tokenClient *http.Client
}

func (t oauth2RoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	// The token exchange and the query share the measurement deadline.
	ctx := context.WithValue(req.Context(), oauth2.HTTPClient, t.tokenClient)
	transport := oauth2.Transport{
		Source: t.config.TokenSource(ctx),
		Base:   t.tokenClient.Transport,
	}
	return transport.RoundTrip(req)
}
