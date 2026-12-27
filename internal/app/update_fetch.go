package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// updateAPIBase is the GitHub API endpoint used for read-only update checks
// when the signed updater is not available (development builds, package
// manager installs, or platforms where the app cannot write its install dir).
// Tests replace it with a local server.
var (
	updateAPIBase    = "https://api.github.com"
	updateHTTPClient = &http.Client{Timeout: 20 * time.Second}
	openExternalURL  = openURLDefault
)

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
}

// fetchLatestRelease asks the GitHub releases API for a version newer than
// current. When allowPrerelease is true it considers every published release
// and returns the highest semantic version; otherwise only the latest stable
// release is inspected. Returning (nil, nil) means the app is up to date.
func fetchLatestRelease(ctx context.Context, repo, current string, allowPrerelease bool) (*UpdateInfo, error) {
	repo = strings.Trim(strings.TrimSpace(repo), "/")
	if repo == "" {
		return nil, errors.New("no update repository is configured")
	}
	endpoint := updateAPIBase + "/repos/" + repo + "/releases/latest"
	if allowPrerelease {
		endpoint = updateAPIBase + "/repos/" + repo + "/releases?per_page=30"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MyDB/"+current)
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := updateHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		if allowPrerelease {
			return nil, nil
		}
		return nil, fmt.Errorf("no published releases found for %s", repo)
	}
	if resp.StatusCode != http.StatusOK {
		var apiErr struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &apiErr)
		if apiErr.Message != "" {
			return nil, fmt.Errorf("GitHub: %s", apiErr.Message)
		}
		return nil, fmt.Errorf("GitHub returned %s", resp.Status)
	}
	var releases []ghRelease
	if allowPrerelease {
		if err := json.Unmarshal(body, &releases); err != nil {
			return nil, fmt.Errorf("reading releases: %w", err)
		}
	} else {
		var r ghRelease
		if err := json.Unmarshal(body, &r); err != nil {
			return nil, fmt.Errorf("reading release: %w", err)
		}
		releases = []ghRelease{r}
	}
	var best *ghRelease
	for i := range releases {
		r := &releases[i]
		if r.Draft || r.TagName == "" {
			continue
		}
		if r.Prerelease && !allowPrerelease {
			continue
		}
		ver := strings.TrimPrefix(strings.TrimSpace(r.TagName), "v")
		if compareSemver(ver, current) <= 0 {
			continue
		}
		if best == nil || compareSemver(ver, strings.TrimPrefix(strings.TrimSpace(best.TagName), "v")) > 0 {
			best = r
		}
	}
	if best == nil {
		return nil, nil
	}
	return &UpdateInfo{
		Version: strings.TrimPrefix(strings.TrimSpace(best.TagName), "v"),
		Notes:   best.Body,
		URL:     best.HTMLURL,
	}, nil
}

// compareSemver compares two semantic versions, ignoring build metadata and
// tolerating a leading "v" and missing minor/patch parts. It returns -1, 0 or
// 1 when a is older than, equal to or newer than b.
func compareSemver(a, b string) int {
	an, apre := parseSemver(a)
	bn, bpre := parseSemver(b)
	for i := 0; i < 3; i++ {
		if an[i] != bn[i] {
			if an[i] < bn[i] {
				return -1
			}
			return 1
		}
	}
	if len(apre) == 0 && len(bpre) == 0 {
		return 0
	}
	if len(apre) == 0 {
		return 1
	}
	if len(bpre) == 0 {
		return -1
	}
	for i := 0; i < len(apre) || i < len(bpre); i++ {
		if i >= len(apre) {
			return -1
		}
		if i >= len(bpre) {
			return 1
		}
		x, y := apre[i], bpre[i]
		xn, xerr := strconv.Atoi(x)
		yn, yerr := strconv.Atoi(y)
		switch {
		case xerr == nil && yerr == nil:
			if xn != yn {
				if xn < yn {
					return -1
				}
				return 1
			}
		case xerr == nil:
			return -1
		case yerr == nil:
			return 1
		default:
			if x != y {
				if x < y {
					return -1
				}
				return 1
			}
		}
	}
	return 0
}

func parseSemver(v string) ([3]int, []string) {
	var nums [3]int
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	var pre []string
	if i := strings.IndexByte(v, '-'); i >= 0 {
		pre = strings.Split(v[i+1:], ".")
		v = v[:i]
	}
	for i, part := range strings.Split(v, ".") {
		if i >= 3 {
			break
		}
		// Accept numeric prefixes such as "0" in "0-beta"; stop at non-digits.
		end := 0
		for end < len(part) && part[end] >= '0' && part[end] <= '9' {
			end++
		}
		if end > 0 {
			nums[i], _ = strconv.Atoi(part[:end])
		}
	}
	return nums, pre
}
