package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	movie  = `{"node":{"item":{"id":"tt1","titleText":{"text":"A Film"},"titleType":{"id":"movie"}}}}`
	series = `{"node":{"item":{"id":"tt2","titleText":{"text":"A Series"},"titleType":{"id":"tvSeries"}}}}`
	short  = `{"node":{"item":{"id":"tt3","titleText":{"text":"A Short"},"titleType":{"id":"short"}}}}`
	last   = `"pageInfo":{"hasNextPage":false}`
)

func TestLists(t *testing.T) {
	list := func(total, edges, info string) string {
		return `{"data":{"list":{"items":{"total":` + total + `,"edges":[` + edges + `],` + info + `}}}}`
	}
	more := func(cursor string) string { return `"pageInfo":{"hasNextPage":true,"endCursor":"` + cursor + `"}` }
	failed := func(code string) string {
		return `{"errors":[{"message":"no","extensions":{"code":"` + code + `"}}],"data":{"list":{"items":null}}}`
	}
	tests := []struct {
		name, path string
		replies    []string // "" is an HTTP 403
		status     int
		ids        string
	}{
		{"leaves out series", "/list/ls1", []string{list("2", movie+","+series, last)}, 200, "tt1"},
		{"reads every page", "/list/ls1/", []string{list("2", movie, more("x")), list("2", short, last)}, 200, "tt1 tt3"},
		{"empty list", "/list/ls1", []string{list("0", "", last)}, 200, ""},
		{"watchlist", "/user/ur1/watchlist", []string{`{"data":{"watchlist":{"items":{"total":1,"edges":[` + movie + `],` + last + `}}}}`}, 200, "tt1"},
		{"profile address", "/user/p.ab1/watchlist/", []string{`{"data":{"userProfile":{"userId":"ur1"}}}`,
			`{"data":{"watchlist":{"items":{"total":1,"edges":[` + movie + `],` + last + `}}}}`}, 200, "tt1"},
		{"chart", "/chart/top", []string{`{"data":{"chartTitles":{"total":1,"edges":[{"node":{"id":"tt4","titleText":{"text":"T"},"titleType":{"id":"movie"}}}],` + last + `}}}`}, 200, "tt4"},
		{"second page fails", "/list/ls1", []string{list("2", movie, more("x")), ""}, 502, ""},
		{"fewer than promised", "/list/ls1", []string{list("2", movie, last)}, 502, ""},
		{"same cursor again", "/list/ls1", []string{list("3", movie, more("x")), list("3", short, more("x"))}, 502, ""},
		{"no list", "/list/ls1", []string{`{"data":{"list":null}}`}, 502, ""},
		{"not JSON", "/list/ls1", []string{`<html>`}, 502, ""},
		{"private", "/list/ls1", []string{failed("FORBIDDEN")}, 403, ""},
		{"missing", "/list/ls1", []string{failed("RESOURCE_NOT_FOUND")}, 404, ""},
		{"TV chart", "/chart/toptv", nil, 404, ""},
		{"ratings", "/user/ur1/ratings", nil, 404, ""},
		{"injection", `/list/ls1"){x}`, nil, 404, ""},
		{"health", "/health", nil, 200, "-"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			asked := 0
			imdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("x-imdb-client-name") == "" {
					t.Error("client not named")
				}
				if asked >= len(test.replies) {
					t.Error("asked IMDb too often")
					return
				}
				body := test.replies[asked]
				asked++
				if body == "" {
					w.WriteHeader(403)
				}
				_, _ = w.Write([]byte(body))
			}))
			defer imdb.Close()
			imdbURL = imdb.URL

			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", "/", nil)
			r.URL.Path = test.path
			handle(w, r)
			if w.Code != test.status {
				t.Fatalf("status %d, want %d: %s", w.Code, test.status, w.Body)
			}
			if asked != len(test.replies) {
				t.Errorf("asked IMDb %d times, want %d", asked, len(test.replies))
			}
			if w.Code != 200 || test.ids == "-" {
				return
			}
			var got []film
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got == nil {
				t.Fatalf("not a list: %s", w.Body)
			}
			ids := []string{}
			for _, f := range got {
				ids = append(ids, f.IMDbID)
			}
			if strings.Join(ids, " ") != test.ids {
				t.Errorf("got %v, want %s", ids, test.ids)
			}
		})
	}
}
