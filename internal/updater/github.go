// SPDX-License-Identifier: GPL-2.0-only

package updater

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/netproxy"
)

const (
	DefaultRepo    = "Zhaoyikaiii/deskflow-go"
	DefaultBaseURL = "https://github.com"

	maxAtomBytes     = 2 << 20 // 2 MiB
	maxChecksumBytes = 1 << 20 // 1 MiB
	maxListedTags    = 20
	headerTimeout    = 20 * time.Second
)

var (
	ErrReleaseNotFound  = errors.New("release_not_found")
	ErrAssetNotFound    = errors.New("asset_not_found")
	ErrChecksumMissing  = errors.New("checksum_missing")
	ErrChecksumMismatch = errors.New("checksum_mismatch")
)

func newDefaultHTTPClient() *http.Client {
	return &http.Client{
		Transport:     netproxy.Transport().Clone(),
		CheckRedirect: checkSafeRedirect,
	}
}

func checkSafeRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if !isAllowedURL(req.URL) {
		return fmt.Errorf("refusing non-HTTPS redirect to %s", req.URL.Redacted())
	}
	return nil
}

func isAllowedURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		if host == "localhost" {
			return true
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return true
		}
	}
	return false
}

func (m *Manager) doRequest(ctx context.Context, method, rawURL string) (*http.Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !isAllowedURL(u) {
		return nil, fmt.Errorf("refusing request to %q: HTTPS required", rawURL)
	}
	reqCtx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(reqCtx, method, rawURL, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("User-Agent", "deskflow-go-updater")
	timer := time.AfterFunc(headerTimeout, cancel)
	resp, err := m.httpClient.Do(req)
	if !timer.Stop() {
		if err == nil {
			resp.Body.Close()
		}
		cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("request to %s timed out", rawURL)
	}
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelOnClose) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

func (m *Manager) buildRelease(rawTag, publishedAt, notes string, changes []string) (Release, error) {
	tag, version, err := NormalizeTag(rawTag)
	if err != nil {
		return Release{}, err
	}
	assetName, _ := AssetNameForPlatform(m.goos, m.goarch, version)
	base := strings.TrimRight(m.baseURL, "/") + "/" + m.repo
	dlURL := ""
	if assetName != "" {
		dlURL = fmt.Sprintf("%s/releases/download/%s/%s", base, tag, assetName)
	}
	cmp := CompareVersion(version, m.currentVersion)
	return Release{
		Tag:          tag,
		Version:      version,
		AssetName:    assetName,
		DownloadURL:  dlURL,
		ChecksumsURL: fmt.Sprintf("%s/releases/download/%s/SHA256SUMS.txt", base, tag),
		ReleaseURL:   fmt.Sprintf("%s/releases/tag/%s", base, tag),
		PublishedAt:  publishedAt,
		Notes:        notes,
		Changes:      changes,
		IsNewer:      cmp > 0,
		IsCurrent:    cmp == 0,
	}, nil
}

// resolveLatestTag resolves the latest GitHub release tag via /releases/latest
// redirect, avoiding GitHub's unauthenticated REST API rate limit.
func (m *Manager) resolveLatestTag(ctx context.Context) (string, error) {
	latestURL := fmt.Sprintf("%s/%s/releases/latest", strings.TrimRight(m.baseURL, "/"), m.repo)
	resp, err := m.doRequest(ctx, http.MethodGet, latestURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusNotFound {
		return "", ErrReleaseNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("unexpected status %d resolving latest release", resp.StatusCode)
	}
	tag, ok := tagFromReleaseURL(resp.Request.URL.Path)
	if !ok {
		return "", ErrReleaseNotFound
	}
	canonical, _, err := NormalizeTag(tag)
	if err != nil {
		return "", ErrReleaseNotFound
	}
	return canonical, nil
}

func tagFromReleaseURL(urlPath string) (string, bool) {
	cleaned := strings.TrimRight(urlPath, "/")
	const marker = "/releases/tag/"
	idx := strings.Index(cleaned, marker)
	if idx < 0 {
		return "", false
	}
	tag := cleaned[idx+len(marker):]
	if tag == "" || strings.Contains(tag, "/") {
		return "", false
	}
	return tag, true
}

type atomFeed struct {
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	ID      string     `xml:"id"`
	Title   string     `xml:"title"`
	Updated string     `xml:"updated"`
	Links   []atomLink `xml:"link"`
	Content string     `xml:"content"`
}

type atomLink struct {
	Rel  string `xml:"rel,attr"`
	Href string `xml:"href,attr"`
}

// listReleases parses GitHub's rate-limit-free /releases.atom feed to discover
// published release tags, timestamps, and concise release notes.
func (m *Manager) listReleases(ctx context.Context) ([]Release, error) {
	feedURL := fmt.Sprintf("%s/%s/releases.atom", strings.TrimRight(m.baseURL, "/"), m.repo)
	resp, err := m.doRequest(ctx, http.MethodGet, feedURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrReleaseNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("releases feed returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAtomBytes))
	if err != nil {
		return nil, err
	}
	var feed atomFeed
	if err := xml.Unmarshal(data, &feed); err != nil {
		return nil, fmt.Errorf("parse releases feed: %w", err)
	}
	seen := make(map[string]struct{}, len(feed.Entries))
	var releases []Release
	for _, entry := range feed.Entries {
		rawTag := extractEntryTag(entry)
		if rawTag == "" {
			continue
		}
		changes := parseAtomChanges(entry.Content, rawTag)
		notes := strings.Join(changes, "\n")
		rel, err := m.buildRelease(rawTag, strings.TrimSpace(entry.Updated), notes, changes)
		if err != nil {
			continue
		}
		if _, dup := seen[rel.Tag]; dup {
			continue
		}
		seen[rel.Tag] = struct{}{}
		releases = append(releases, rel)
	}
	sort.Slice(releases, func(i, j int) bool {
		return CompareVersion(releases[i].Version, releases[j].Version) > 0
	})
	if len(releases) > maxListedTags {
		releases = releases[:maxListedTags]
	}
	return releases, nil
}

func extractEntryTag(entry atomEntry) string {
	for _, link := range entry.Links {
		if u, err := url.Parse(link.Href); err == nil {
			if tag, ok := tagFromReleaseURL(u.Path); ok {
				return tag
			}
		}
	}
	if base := path.Base(strings.TrimSpace(entry.ID)); base != "" && base != "." && base != "/" {
		if tag, _, err := NormalizeTag(base); err == nil {
			return tag
		}
	}
	return ""
}

func parseAtomChanges(raw, tag string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	cleaned := stripHTMLBlock(raw, "pre")
	cleaned = stripHTMLBlock(cleaned, "div")
	replacer := strings.NewReplacer(
		"<br>", "\n", "<br/>", "\n", "<br />", "\n",
		"</p>", "\n", "</li>", "\n", "</h1>", "\n", "</h2>", "\n", "</h3>", "\n",
	)
	s := replacer.Replace(cleaned)
	var b strings.Builder
	b.Grow(len(s))
	inTag := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			inTag = true
		case '>':
			inTag = false
		default:
			if !inTag {
				b.WriteByte(s[i])
			}
		}
	}
	decoded := html.UnescapeString(b.String())
	var items []string
	skipSection := false
	for line := range strings.SplitSeq(decoded, "\n") {
		trimmed := strings.TrimSpace(strings.TrimLeft(line, "•-* "))
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "quick install") || strings.HasPrefix(lower, "manual download") || strings.HasPrefix(lower, "checksums:") {
			skipSection = true
			continue
		}
		if skipSection {
			continue
		}
		if lower == "what's new" || lower == "what’s new" || lower == "highlights" || lower == "deskflow go "+strings.ToLower(tag) {
			continue
		}
		if strings.HasPrefix(lower, "full changelog:") || strings.HasPrefix(lower, "full changelog :") {
			continue
		}
		if len(trimmed) > 180 {
			trimmed = trimmed[:180] + "…"
		}
		items = append(items, trimmed)
		if len(items) >= 8 {
			break
		}
	}
	return items
}

func stripHTMLBlock(s, tag string) string {
	openPrefix := "<" + tag
	closeTag := "</" + tag + ">"
	for {
		lower := strings.ToLower(s)
		start := strings.Index(lower, openPrefix)
		if start < 0 {
			return s
		}
		end := strings.Index(lower[start:], closeTag)
		if end < 0 {
			return s[:start]
		}
		s = s[:start] + "\n" + s[start+end+len(closeTag):]
	}
}

func (m *Manager) fetchCommitChanges(ctx context.Context, targetTag, baseTag string) []string {
	targetEntries, err := m.fetchCommitFeed(ctx, targetTag)
	if err != nil || len(targetEntries) == 0 {
		return nil
	}
	var stopSHA string
	if baseTag != "" && baseTag != targetTag {
		if baseEntries, err := m.fetchCommitFeed(ctx, baseTag); err == nil && len(baseEntries) > 0 {
			stopSHA = commitSHA(baseEntries[0].ID)
		}
	}
	var changes []string
	for _, entry := range targetEntries {
		sha := commitSHA(entry.ID)
		if stopSHA != "" && sha == stopSHA {
			break
		}
		subject := commitSubject(entry)
		if subject == "" {
			continue
		}
		changes = append(changes, subject)
		if len(changes) >= 10 {
			break
		}
	}
	return changes
}

func (m *Manager) fetchCommitFeed(ctx context.Context, tag string) ([]atomEntry, error) {
	feedURL := fmt.Sprintf("%s/%s/commits/%s.atom", strings.TrimRight(m.baseURL, "/"), m.repo, tag)
	resp, err := m.doRequest(ctx, http.MethodGet, feedURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("commits feed returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAtomBytes))
	if err != nil {
		return nil, err
	}
	var feed atomFeed
	if err := xml.Unmarshal(data, &feed); err != nil {
		return nil, err
	}
	return feed.Entries, nil
}

func commitSHA(id string) string {
	return path.Base(strings.TrimSpace(id))
}

func commitSubject(entry atomEntry) string {
	if raw := strings.TrimSpace(entry.Content); raw != "" {
		var b strings.Builder
		inTag := false
		for i := 0; i < len(raw); i++ {
			switch raw[i] {
			case '<':
				inTag = true
			case '>':
				inTag = false
			default:
				if !inTag {
					b.WriteByte(raw[i])
				}
			}
		}
		decoded := html.UnescapeString(b.String())
		for line := range strings.SplitSeq(decoded, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				return trimmed
			}
		}
	}
	return strings.TrimSpace(entry.Title)
}

// ParseChecksum parses a sha256sum-formatted manifest and returns the lowercase
// 64-char hex digest matching assetName.
func ParseChecksum(data []byte, assetName string) (string, error) {
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(fields[0])
		name := strings.TrimPrefix(fields[1], "*")
		name = strings.TrimPrefix(name, "./")
		if name != assetName {
			continue
		}
		if len(sum) != 64 {
			continue
		}
		if _, err := hex.DecodeString(sum); err != nil {
			continue
		}
		return sum, nil
	}
	return "", ErrChecksumMissing
}

func (m *Manager) fetchExpectedChecksum(ctx context.Context, rel Release) (string, error) {
	resp, err := m.doRequest(ctx, http.MethodGet, rel.ChecksumsURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", ErrReleaseNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download checksums: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksumBytes))
	if err != nil {
		return "", err
	}
	return ParseChecksum(body, rel.AssetName)
}

func (m *Manager) downloadAndVerify(
	ctx context.Context,
	rel Release,
	destPath string,
	expectedSHA string,
	onProgress func(downloaded, total int64),
) error {
	resp, err := m.doRequest(ctx, http.MethodGet, rel.DownloadURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ErrAssetNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download asset: HTTP %d", resp.StatusCode)
	}
	total := resp.ContentLength
	if total > maxDownloadBytes {
		return fmt.Errorf("asset too large (%d bytes)", total)
	}
	f, err := os.Create(destPath)
	if err != nil {
		return err
	}
	hasher := sha256.New()
	reader := &progressReader{
		r:     io.LimitReader(resp.Body, maxDownloadBytes+1),
		total: total,
		fn:    onProgress,
	}
	n, copyErr := io.Copy(io.MultiWriter(f, hasher), reader)
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n > maxDownloadBytes {
		return fmt.Errorf("asset exceeds maximum size (%d bytes)", maxDownloadBytes)
	}
	if onProgress != nil {
		onProgress(n, max(total, n))
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actual, expectedSHA) {
		return ErrChecksumMismatch
	}
	return nil
}

type progressReader struct {
	r     io.Reader
	n     int64
	total int64
	fn    func(downloaded, total int64)
	last  time.Time
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	p.n += int64(n)
	if p.fn != nil && (err != nil || (p.total > 0 && p.n >= p.total) || time.Since(p.last) >= 100*time.Millisecond) {
		p.last = time.Now()
		p.fn(p.n, p.total)
	}
	return n, err
}
