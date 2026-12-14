//go:build !e2e

package main

import (
	"net/http"

	"my-bilibili/cmd/my-bilibili/internal/liveverify"
	"my-bilibili/internal/account"
	accountapi "my-bilibili/internal/adapters/bilibili/account"
	catalogapi "my-bilibili/internal/adapters/bilibili/catalog"
	"my-bilibili/internal/adapters/bilibili/transport"
	"my-bilibili/internal/adapters/credentials"
	"my-bilibili/internal/adapters/localhistory"
	"my-bilibili/internal/adapters/mpv"
	"my-bilibili/internal/catalog"
	"my-bilibili/internal/history"
	"my-bilibili/internal/playback"
	"my-bilibili/internal/previewbundle"
)

func clientBuildMode() (bool, string, error) { return false, "", nil }

func composeClient(_ string, options clientOptions) (clientBackend, error) {
	if options.fixture || options.scenario != "" {
		return clientBackend{}, catalog.Invalid
	}
	var verifier *liveverify.Run
	var err error
	if options.verifyPath != "" {
		verifier, err = liveverify.Prepare(options.verifyPath)
		if err != nil {
			return clientBackend{}, err
		}
	}
	return composeNormalClient(verifier)
}

func composeNormalClient(verifier *liveverify.Run) (clientBackend, error) {
	directory := ""
	if verifier != nil {
		directory = verifier.HistoryDirectory()
	}
	local, err := localhistory.New(directory)
	if err != nil {
		if verifier != nil {
			verifier.Stop()
		}
		return clientBackend{}, err
	}
	var accountStore account.Store = credentials.New()
	var historyStore history.Store = local
	var api http.RoundTripper = clientHTTPTransport()
	var cover http.RoundTripper = clientHTTPTransport()
	var opener playback.Opener = mpv.Opener{Library: previewbundle.Library, Policy: playback.HTTPSPolicy{}}
	if verifier != nil {
		accountStore = verifier.AccountStore(accountStore)
		historyStore, err = verifier.HistoryStore(historyStore)
		if err != nil {
			verifier.Stop()
			return clientBackend{}, err
		}
		api, cover = verifier.APITransport(api), verifier.CoverTransport(cover)
		opener = verifier.Opener(opener)
	}
	metrics := &clientMetrics{}
	api = countedTransport{delegate: api, activity: &metrics.api}
	cover = countedTransport{delegate: cover, activity: &metrics.cover}
	gateway := accountapi.New(api)
	service := transport.New(api)
	config := clientConfig{gateway: gateway, store: accountStore, closeGateway: gateway.Close, service: service,
		coverTransport: cover, historyStore: historyStore, opener: opener, policy: playback.HTTPSPolicy{}, metrics: metrics}
	if verifier == nil {
		config.newFeed = guestRecommendationSource
	}
	return clientBackend{config: config, verify: verifier}, nil
}

func guestRecommendationSource(_ *transport.Scope, details *catalogapi.Client) catalog.RecommendationSource {
	return details
}
