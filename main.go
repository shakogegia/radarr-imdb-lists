// Radarr IMDb Lists hands public IMDb lists to Radarr as "StevenLu Custom" lists.
//
// It keeps nothing between requests. A list that can't be read in full is an
// error, never a short list: Radarr may be set to remove films that leave a list.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"runtime/debug"
	"strings"
	"time"
)

const pageSize = 250

var imdbURL = "https://graphql.imdb.com/"

var client = &http.Client{
	Timeout: 20 * time.Second,
	// Radarr asks a few times a day, so an open connection would only hold memory.
	Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true},
}

// One list at a time, so several requests at once can't add up in memory.
var turn = make(chan struct{}, 1)

var (
	userPath  = regexp.MustCompile(`^/user/(ur\d+|p\.[a-z0-9]+)(?:/watchlist)?/?$`)
	listPath  = regexp.MustCompile(`^/list/(ls\d+)/?$`)
	chartPath = regexp.MustCompile(`^/chart/([a-z-]+)/?$`)
)

var charts = map[string]string{
	"top":                "TOP_RATED_MOVIES",
	"moviemeter":         "MOST_POPULAR_MOVIES",
	"bottom":             "LOWEST_RATED_MOVIES",
	"top-english-movies": "TOP_RATED_ENGLISH_MOVIES",
}

// Everything else, such as series, episodes and games, is left out.
var filmTypes = map[string]bool{
	"movie": true, "tvMovie": true, "tvSpecial": true,
	"short": true, "tvShort": true, "video": true,
}

type film struct {
	Title  string `json:"title"`
	IMDbID string `json:"imdb_id"`
}

type title struct {
	ID        string
	TitleText struct{ Text string }
	TitleType struct{ ID string }
}

type titles struct {
	Total int
	Edges []struct {
		Node struct {
			title        // a chart's node is the title
			Item  *title // a list's node holds it
		}
	}
	PageInfo struct {
		HasNextPage bool
		EndCursor   string
	}
}

type reply struct {
	Data struct {
		UserProfile *struct{ UserID string }
		ChartTitles *titles
		List        *struct{ Items *titles }
		Watchlist   *struct{ Items *titles }
	}
	Errors []struct {
		Message    string
		Extensions struct{ Code string }
	}
}

// statusError is a failure with an HTTP status more telling than 502.
type statusError struct {
	status  int
	message string
}

func (e statusError) Error() string { return e.message }

func ask(query string, variables map[string]any) (*reply, error) {
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequest(http.MethodPost, imdbURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "Mozilla/5.0")
	// Since December 2026 IMDb answers 403 to a request that doesn't name its client.
	request.Header.Set("x-imdb-client-name", "imdb-web-next")

	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("IMDb answered HTTP %d", response.StatusCode)
	}
	var r reply
	if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&r); err != nil {
		return nil, fmt.Errorf("unreadable answer from IMDb: %w", err)
	}
	if len(r.Errors) > 0 {
		switch r.Errors[0].Extensions.Code {
		case "FORBIDDEN":
			return nil, statusError{http.StatusForbidden, "this list is private: make it public on IMDb"}
		case "RESOURCE_NOT_FOUND", "BAD_USER_INPUT":
			return nil, statusError{http.StatusNotFound, "IMDb doesn't know this list"}
		}
		return nil, fmt.Errorf("IMDb says: %.200s", r.Errors[0].Message)
	}
	return &r, nil
}

const (
	titleFields = `id titleText { text } titleType { id }`
	pageFields  = `pageInfo { hasNextPage endCursor }`
	itemFields  = `items(first: $first, after: $after) { total edges { node { item { ... on Title { ` +
		titleFields + ` } } } } ` + pageFields + ` }`
)

// source turns a request path, the same as on imdb.com, into a query and its variables.
func source(path string) (string, map[string]any, error) {
	if m := userPath.FindStringSubmatch(path); m != nil {
		user := m[1]
		if strings.HasPrefix(user, "p.") {
			r, err := ask(`query ($id: ID!) { userProfile(input: {profileId: $id}) { userId } }`, map[string]any{"id": user})
			if err != nil {
				return "", nil, err
			}
			if r.Data.UserProfile == nil || r.Data.UserProfile.UserID == "" {
				return "", nil, statusError{http.StatusNotFound, "IMDb doesn't know this user"}
			}
			user = r.Data.UserProfile.UserID
		}
		return `query ($id: ID!, $first: Int!, $after: ID) { watchlist: predefinedList(classType: WATCH_LIST, userId: $id) { ` +
			itemFields + ` } }`, map[string]any{"id": user}, nil
	}
	if m := listPath.FindStringSubmatch(path); m != nil {
		return `query ($id: ID!, $first: Int!, $after: ID) { list(id: $id) { ` + itemFields + ` } }`, map[string]any{"id": m[1]}, nil
	}
	if m := chartPath.FindStringSubmatch(path); m != nil && charts[m[1]] != "" {
		return `query ($first: Int!, $after: String) { chartTitles(chart: {chartType: ` + charts[m[1]] + `}, first: $first, after: $after) { ` +
			`total edges { node { ` + titleFields + ` } } ` + pageFields + ` } }`, map[string]any{}, nil
	}
	return "", nil, statusError{http.StatusNotFound,
		"use /user/<ur… or p.…>/watchlist, /list/<ls…> or /chart/<top, moviemeter, bottom or top-english-movies>"}
}

func films(path string) ([]film, error) {
	query, variables, err := source(path)
	if err != nil {
		return nil, err
	}
	variables["first"] = pageSize
	found, read := []film{}, 0
	for {
		r, err := ask(query, variables)
		if err != nil {
			return nil, err
		}
		page := r.Data.ChartTitles
		if r.Data.List != nil {
			page = r.Data.List.Items
		}
		if r.Data.Watchlist != nil {
			page = r.Data.Watchlist.Items
		}
		if page == nil {
			return nil, errors.New("IMDb sent no list")
		}
		read += len(page.Edges)
		for _, edge := range page.Edges {
			t := &edge.Node.title
			if edge.Node.Item != nil {
				t = edge.Node.Item
			}
			if t.ID != "" && filmTypes[t.TitleType.ID] {
				found = append(found, film{t.TitleText.Text, t.ID})
			}
		}
		next := page.PageInfo.EndCursor
		if !page.PageInfo.HasNextPage {
			if read < page.Total {
				return nil, fmt.Errorf("IMDb sent only %d of %d titles", read, page.Total)
			}
			return found, nil
		}
		if len(page.Edges) == 0 || next == "" || next == variables["after"] {
			return nil, fmt.Errorf("IMDb stopped after %d of %d titles", read, page.Total)
		}
		variables["after"] = next
	}
}

func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		answer(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET only"})
		return
	}
	if r.URL.Path == "/health" {
		answer(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	select {
	case turn <- struct{}{}:
	case <-r.Context().Done():
		return
	}
	defer func() {
		debug.FreeOSMemory() // hand it back now, not minutes later
		<-turn
	}()

	list, err := films(r.URL.Path)
	if err != nil {
		status := http.StatusBadGateway
		var known statusError
		if errors.As(err, &known) {
			status = known.status
		}
		log.Printf("%q: %v", r.URL.Path, err)
		answer(w, status, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("%q: %d films", r.URL.Path, len(list))
	answer(w, http.StatusOK, list)
}

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func main() {
	// The image has no shell or curl, so the program checks itself.
	if len(os.Args) > 1 && os.Args[1] == "health" {
		response, err := http.Get("http://127.0.0.1:8000/health")
		if err != nil || response.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		return
	}
	server := &http.Server{
		Addr:              ":8000",
		Handler:           http.HandlerFunc(handle),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       10 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}
	log.Print("listening on :8000")
	log.Fatal(server.ListenAndServe())
}
