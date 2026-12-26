package transport

import (
	"net/url"
	"testing"

	"my-bilibili/internal/catalog"
)

func TestSearchRouteOptions(t *testing.T) {
	for _, tc := range []struct {
		params string
		valid  bool
	}{
		{"search_type=video&order=dm&duration=4&tids=188", true},
		{"order=stow&duration=0&tids=0", true},
		{"search_type=bili_user&order=0&order_sort=0", true},
		{"search_type=bili_user&order=fans&order_sort=1", true},
		{"search_type=bili_user&order=level&order_sort=0", true},
		{"order=fans", false}, {"order=", false}, {"duration=5", false}, {"duration=-1", false},
		{"tids=03", false}, {"tids=999", false}, {"order_sort=0", false}, {"duration=1&duration=2", false},
		{"search_type=bili_user&order=click", false}, {"search_type=bili_user&order=0&order_sort=1", false},
		{"search_type=bili_user&order=level&order_sort=2", false}, {"search_type=bili_user&tids=0", false},
		{"search_type=bili_user&duration=0", false},
	} {
		q, err := url.ParseQuery("keyword=test&page=1&" + tc.params)
		if err != nil {
			t.Fatal(err)
		}
		r, err := routeRequest(Search, q, true)
		if tc.valid && (err != nil || r.needs != wbiPreparation|browserPreparation) || !tc.valid && err != catalog.Invalid {
			t.Errorf("%s: %v", tc.params, err)
		}
	}
}
