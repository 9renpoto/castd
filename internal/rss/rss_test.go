package rss

import (
	"bytes"
	"encoding/xml"
	"strings"
	"testing"
	"time"
)

type parsedChannelLink struct {
	XMLName xml.Name
	Href    string `xml:"href,attr"`
	Rel     string `xml:"rel,attr"`
	Type    string `xml:"type,attr"`
	Text    string `xml:",chardata"`
}

type parsedFeed struct {
	XMLName xml.Name `xml:"rss"`
	Version string   `xml:"version,attr"`
	Channel struct {
		Title          string              `xml:"title"`
		Description    string              `xml:"description"`
		Links          []parsedChannelLink `xml:"link"`
		Language       string              `xml:"language"`
		LastBuildDate  string              `xml:"lastBuildDate"`
		ItunesBlock    string              `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd block"`
		PodcastLocked  string              `xml:"https://podcastindex.org/namespace/1.0 locked"`
		ItunesAuthor   string              `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd author"`
		ItunesExplicit string              `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd explicit"`
		ItunesImage    struct {
			Href string `xml:"href,attr"`
		} `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd image"`
		Items []struct {
			Title       string `xml:"title"`
			Description string `xml:"description"`
			Link        string `xml:"link"`
			GUID        struct {
				IsPermaLink string `xml:"isPermaLink,attr"`
				Value       string `xml:",chardata"`
			} `xml:"guid"`
			PubDate   string `xml:"pubDate"`
			Enclosure struct {
				URL    string `xml:"url,attr"`
				Length int64  `xml:"length,attr"`
				Type   string `xml:"type,attr"`
			} `xml:"enclosure"`
			Duration int64  `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd duration"`
			Explicit string `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd explicit"`
		} `xml:"item"`
	} `xml:"channel"`
}

func findChannelLinks(links []parsedChannelLink) (rssLink string, atomHref, atomRel, atomType string) {
	for _, l := range links {
		switch l.XMLName.Space {
		case "":
			rssLink = l.Text
		case "http://www.w3.org/2005/Atom":
			atomHref = l.Href
			atomRel = l.Rel
			atomType = l.Type
		}
	}
	return rssLink, atomHref, atomRel, atomType
}

func TestRenderEmptyFeed(t *testing.T) {
	t.Parallel()

	ch := Channel{
		Title:         "Private Audio",
		Description:   "Internal feed",
		PublicBaseURL: "https://pod.example.com/",
		Language:      "en",
		LastBuildDate: time.Date(2026, 12, 15, 5, 0, 0, 0, time.UTC),
	}

	out, err := Render(ch, nil)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	raw := string(out)
	if !strings.HasPrefix(raw, `<?xml version="1.0" encoding="UTF-8"?>`) {
		t.Fatalf("missing UTF-8 XML declaration in:\n%s", raw)
	}
	for _, wantAttr := range []string{
		`xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"`,
		`xmlns:atom="http://www.w3.org/2005/Atom"`,
		`xmlns:podcast="https://podcastindex.org/namespace/1.0"`,
		`<itunes:block>yes</itunes:block>`,
		`<podcast:locked>yes</podcast:locked>`,
		`<itunes:explicit>false</itunes:explicit>`,
	} {
		if !strings.Contains(raw, wantAttr) {
			t.Fatalf("output missing %q:\n%s", wantAttr, raw)
		}
	}
	if strings.Contains(raw, "<itunes:author>") || strings.Contains(raw, "<itunes:image") {
		t.Fatalf("unexpected optional channel tags in:\n%s", raw)
	}

	var parsed parsedFeed
	if err := xml.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("xml.Unmarshal() error = %v\n%s", err, raw)
	}
	if parsed.Version != "2.0" {
		t.Fatalf("rss version = %q, want 2.0", parsed.Version)
	}
	rssLink, atomHref, atomRel, atomType := findChannelLinks(parsed.Channel.Links)
	if rssLink != "https://pod.example.com" {
		t.Fatalf("channel link = %q, want %q", rssLink, "https://pod.example.com")
	}
	if atomHref != "https://pod.example.com/feed.xml" ||
		atomRel != "self" ||
		atomType != "application/rss+xml" {
		t.Fatalf("unexpected atom:link = (%q, %q, %q)", atomHref, atomRel, atomType)
	}
	if parsed.Channel.LastBuildDate != "Tue, 15 Dec 2026 05:00:00 +0000" {
		t.Fatalf("lastBuildDate = %q", parsed.Channel.LastBuildDate)
	}
	if len(parsed.Channel.Items) != 0 {
		t.Fatalf("len(items) = %d, want 0", len(parsed.Channel.Items))
	}
}

func TestRenderSortedEpisodesAndEscaping(t *testing.T) {
	t.Parallel()

	explicitTrue := true
	explicitFalse := false
	t1 := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 15, 9, 0, 0, 0, time.FixedZone("JST", 9*3600)) // 00:00 UTC

	episodes := []Episode{
		{
			ID:              "ep-older",
			Title:           "Older Episode",
			Description:     "First recorded",
			PublishedAt:     t1,
			DurationSeconds: 120,
			SizeBytes:       1024,
		},
		{
			ID:              "ep-b",
			Title:           "Tie B",
			Description:     "Second by ID",
			PublishedAt:     t2,
			DurationSeconds: 240,
			SizeBytes:       2048,
			Explicit:        &explicitFalse,
		},
		{
			ID:              "ep-a",
			Title:           `Special & <Quoted> "Episode"`,
			Description:     "Line 1 & <tag> 'ok'",
			PublishedAt:     t2,
			DurationSeconds: 1845,
			SizeBytes:       29520128,
			Link:            "https://example.com/notes/ep-a",
			Explicit:        &explicitTrue,
		},
	}

	ch := Channel{
		Title:         "Team & Notes",
		Description:   "Audio <summary>",
		PublicBaseURL: "https://pod.example.com/sub",
		Link:          "https://example.com",
		Language:      "ja",
		Author:        "Host & Co",
		ImageURL:      "https://cdn.example.com/art.png",
		Explicit:      true,
		LastBuildDate: t2,
	}

	out, err := Render(ch, episodes)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	// Ensure caller slice was not mutated.
	if episodes[0].ID != "ep-older" {
		t.Fatalf("input slice mutated: first element is %q", episodes[0].ID)
	}

	var parsed parsedFeed
	if err := xml.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("xml.Unmarshal() error = %v\n%s", err, string(out))
	}

	if parsed.Channel.ItunesAuthor != "Host & Co" {
		t.Fatalf("itunes:author = %q", parsed.Channel.ItunesAuthor)
	}
	if parsed.Channel.ItunesImage.Href != "https://cdn.example.com/art.png" {
		t.Fatalf("itunes:image href = %q", parsed.Channel.ItunesImage.Href)
	}
	if parsed.Channel.ItunesExplicit != "true" {
		t.Fatalf("itunes:explicit = %q, want true", parsed.Channel.ItunesExplicit)
	}

	if len(parsed.Channel.Items) != 3 {
		t.Fatalf("len(items) = %d, want 3", len(parsed.Channel.Items))
	}

	gotOrder := []string{
		parsed.Channel.Items[0].GUID.Value,
		parsed.Channel.Items[1].GUID.Value,
		parsed.Channel.Items[2].GUID.Value,
	}
	wantOrder := []string{"ep-a", "ep-b", "ep-older"}
	for i := range wantOrder {
		if gotOrder[i] != wantOrder[i] {
			t.Fatalf("item[%d] guid = %q, want %q (all=%v)", i, gotOrder[i], wantOrder[i], gotOrder)
		}
	}

	first := parsed.Channel.Items[0]
	if first.Title != `Special & <Quoted> "Episode"` {
		t.Fatalf("first.Title = %q", first.Title)
	}
	if first.Description != "Line 1 & <tag> 'ok'" {
		t.Fatalf("first.Description = %q", first.Description)
	}
	if first.GUID.IsPermaLink != "false" {
		t.Fatalf("isPermaLink = %q, want false", first.GUID.IsPermaLink)
	}
	if first.PubDate != "Tue, 15 Dec 2026 00:00:00 +0000" {
		t.Fatalf("pubDate = %q", first.PubDate)
	}
	if first.Enclosure.URL != "https://pod.example.com/sub/episodes/ep-a.mp3" ||
		first.Enclosure.Length != 29520128 ||
		first.Enclosure.Type != "audio/mpeg" {
		t.Fatalf("enclosure = %+v", first.Enclosure)
	}
	if first.Duration != 1845 {
		t.Fatalf("duration = %d, want 1845", first.Duration)
	}
	if first.Link != "https://example.com/notes/ep-a" {
		t.Fatalf("link = %q", first.Link)
	}
	if first.Explicit != "true" {
		t.Fatalf("first.Explicit = %q, want true", first.Explicit)
	}

	// Ensure older episode omits optional link and explicit tags.
	if bytes.Contains(out, []byte("<link></link>")) {
		t.Fatalf("unexpected empty <link> in output:\n%s", string(out))
	}
	if parsed.Channel.Items[2].Explicit != "" {
		t.Fatalf("older item explicit = %q, want omitted", parsed.Channel.Items[2].Explicit)
	}
}

func TestRenderValidationErrors(t *testing.T) {
	t.Parallel()

	if _, err := Render(Channel{PublicBaseURL: "https://pod.example.com"}, nil); err == nil {
		t.Fatal("expected error for missing channel title")
	}

	invalidBaseURLs := []struct {
		name string
		url  string
	}{
		{name: "missing", url: ""},
		{name: "query string", url: "https://pod.example.com?token=1"},
		{name: "bare question mark", url: "https://pod.example.com?"},
		{name: "fragment", url: "https://pod.example.com#frag"},
		{name: "bare fragment", url: "https://pod.example.com#"},
		{name: "invalid scheme", url: "ftp://pod.example.com"},
		{name: "missing host", url: "https://"},
	}

	for _, tc := range invalidBaseURLs {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if _, err := Render(Channel{Title: "Cast", PublicBaseURL: tc.url}, nil); err == nil {
				t.Fatalf("expected error for PublicBaseURL %q", tc.url)
			}
		})
	}
}
