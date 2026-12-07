// Package update asks GitHub, at most once a day, whether a newer release exists.
// It only reports; it never downloads or installs anything, and it sends nothing about
// the user (no version, no id; just an anonymous GET of the public releases API).
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"lovethunder/internal/state"
)

// DefaultRepo is the GitHub owner/repo whose releases are checked.
const DefaultRepo = "FURRO404/LoveThunder"

// placeholderRepo is the name older configs and docs used before the repository existed.
// It is never queried, so a stranger who registers that name cannot push "updates".
const placeholderRepo = "owner/LoveThunder"

// Interval is the minimum time between automatic checks.
const Interval = 24 * time.Hour

var repoRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)

// ValidRepo reports whether s looks like owner/repo.
func ValidRepo(s string) bool { return repoRe.MatchString(s) && !strings.Contains(s, "..") }

// Result is what the panel and tray show.
type Result struct {
	Enabled   bool      `json:"enabled"`
	Repo      string    `json:"repo"`
	Current   string    `json:"current"`
	Latest    string    `json:"latest,omitempty"`
	URL       string    `json:"url,omitempty"`
	Available bool      `json:"available"`
	Checked   time.Time `json:"checked,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// Checker does the checks.
type Checker struct {
	Current string              // running version
	Repo    func() string       // owner/repo; "" means DefaultRepo
	Enabled func() bool         // the config toggle
	Store   func() *state.Store // where the last check is kept
	API     string              // default https://api.github.com
	HTTP    *http.Client        // default 10 s timeout
	Now     func() time.Time    // for tests
	Notify  func(r Result)      // called when a new version is first seen
	checkMu sync.Mutex          // one check at a time
	mu      sync.Mutex          // guards lastErr
	lastErr string
}

func (c *Checker) repo() string {
	if c.Repo != nil {
		if r := strings.TrimSpace(c.Repo()); r != "" {
			return r
		}
	}
	return DefaultRepo
}

func (c *Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Status is the last known result, without a network call.
func (c *Checker) Status() Result {
	d := c.Store().Get()
	c.mu.Lock()
	errS := c.lastErr
	c.mu.Unlock()
	r := Result{Enabled: c.Enabled(), Repo: c.repo(), Current: c.Current, Checked: d.UpdateChecked, Error: errS}
	if strings.EqualFold(c.repo(), placeholderRepo) {
		r.Error = "no update repository set"
	}
	if d.UpdateLatest != "" {
		r.Latest, r.URL = d.UpdateLatest, d.UpdateURL
		r.Available = Newer(d.UpdateLatest, c.Current)
	}
	return r
}

// Due reports whether an automatic check should run now.
func (c *Checker) Due() bool {
	return c.Enabled() && !strings.EqualFold(c.repo(), placeholderRepo) && c.now().Sub(c.Store().Get().UpdateChecked) >= Interval
}

// Check asks GitHub now. Automatic callers use Due first; the panel's "Check now" calls it
// directly.
func (c *Checker) Check(ctx context.Context) (Result, error) {
	repo := c.repo()
	if strings.EqualFold(repo, placeholderRepo) {
		return c.Status(), errors.New("no update repository set")
	}
	if !ValidRepo(repo) {
		return c.Status(), fmt.Errorf("bad update repository %q (want owner/repo)", repo)
	}
	c.checkMu.Lock()
	defer c.checkMu.Unlock()
	tag, url, err := c.fetch(ctx, repo)
	before := c.Store().Get().UpdateLatest
	now := c.now()
	c.Store().Update(func(d *state.Data) {
		d.UpdateChecked = now // also on errors: never retry more than once a day
		if err == nil {
			d.UpdateLatest, d.UpdateURL = tag, url
		}
	})
	c.mu.Lock()
	c.lastErr = ""
	if err != nil {
		c.lastErr = err.Error()
	}
	c.mu.Unlock()
	r := c.Status()
	if err == nil && r.Available && tag != before && c.Notify != nil {
		c.Notify(r)
	}
	return r, err
}

func (c *Checker) fetch(ctx context.Context, repo string) (tag, url string, err error) {
	api := c.API
	if api == "" {
		api = "https://api.github.com"
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(api, "/")+"/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "LoveThunder-update-check") // GitHub requires one; no version or id in it
	resp, err := hc.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", "", errors.New("no releases found for " + repo)
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("GitHub answered HTTP %d", resp.StatusCode)
	}
	var rel struct {
		Tag        string `json:"tag_name"`
		HTMLURL    string `json:"html_url"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return "", "", fmt.Errorf("bad GitHub reply: %w", err)
	}
	if rel.Draft || rel.Prerelease || parse(rel.Tag) == nil {
		return "", "", fmt.Errorf("latest release has no usable version tag (%q)", rel.Tag)
	}
	// only ever link to the repo's own release page on github.com
	url = "https://github.com/" + repo + "/releases/tag/" + rel.Tag
	if strings.HasPrefix(rel.HTMLURL, "https://github.com/"+repo+"/") {
		url = rel.HTMLURL
	}
	return rel.Tag, url, nil
}

// Run checks when due: shortly after start, then whenever a day has passed.
func (c *Checker) Run(ctx context.Context) {
	t := time.NewTimer(30 * time.Second) // let the app settle; no burst at login
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if c.Due() {
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			c.Check(cctx)
			cancel()
		}
		t.Reset(time.Hour)
	}
}

// parse reads v1.2.3 / 1.2.3 (a -suffix makes it a pre-release, lower than the plain one).
func parse(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	pre := 0
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		if v[i] == '-' {
			pre = -1
		}
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return nil
	}
	out := make([]int, 4)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out[i] = n
	}
	out[3] = pre
	return out
}

// Newer reports whether latest is a higher version than current. A current version that
// is not a release (like "dev") never shows an update.
func Newer(latest, current string) bool {
	l, c := parse(latest), parse(current)
	if l == nil || c == nil {
		return false
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}
