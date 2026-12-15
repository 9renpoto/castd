package rss

import (
	"bytes"
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	itunesNamespace  = "http://www.itunes.com/dtds/podcast-1.0.dtd"
	atomNamespace    = "http://www.w3.org/2005/Atom"
	podcastNamespace = "https://podcastindex.org/namespace/1.0"
)

// Channel describes podcast channel metadata rendered at the top level of feed.xml.
type Channel struct {
	Title         string
	Description   string
	PublicBaseURL string
	Link          string
	Language      string
	Author        string
	ImageURL      string
	Explicit      bool
	LastBuildDate time.Time
}

// Episode describes a single published audio entry rendered as an RSS <item>.
type Episode struct {
	ID              string
	Title           string
	Description     string
	PublishedAt     time.Time
	DurationSeconds int64
	SizeBytes       int64
	Link            string
	Explicit        *bool
}

type rssDocument struct {
	XMLName      xml.Name   `xml:"rss"`
	Version      string     `xml:"version,attr"`
	XmlnsItunes  string     `xml:"xmlns:itunes,attr"`
	XmlnsAtom    string     `xml:"xmlns:atom,attr"`
	XmlnsPodcast string     `xml:"xmlns:podcast,attr"`
	Channel      rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title          string     `xml:"title"`
	Description    string     `xml:"description"`
	Link           string     `xml:"link"`
	Language       string     `xml:"language"`
	LastBuildDate  string     `xml:"lastBuildDate"`
	AtomLink       atomLink   `xml:"atom:link"`
	ItunesBlock    string     `xml:"itunes:block"`
	PodcastLocked  string     `xml:"podcast:locked"`
	ItunesAuthor   string     `xml:"itunes:author,omitempty"`
	ItunesImage    *itunesImg `xml:"itunes:image,omitempty"`
	ItunesExplicit string     `xml:"itunes:explicit"`
	Items          []rssItem  `xml:"item"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type itunesImg struct {
	Href string `xml:"href,attr"`
}

type rssItem struct {
	Title          string       `xml:"title"`
	Description    string       `xml:"description"`
	Link           string       `xml:"link,omitempty"`
	GUID           rssGUID      `xml:"guid"`
	PubDate        string       `xml:"pubDate"`
	Enclosure      rssEnclosure `xml:"enclosure"`
	ItunesDuration int64        `xml:"itunes:duration"`
	ItunesExplicit string       `xml:"itunes:explicit,omitempty"`
}

type rssGUID struct {
	IsPermaLink string `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

type rssEnclosure struct {
	URL    string `xml:"url,attr"`
	Length int64  `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

// Render generates a deterministic UTF-8 RSS 2.0 feed with iTunes, Atom, and Podcasting 2.0 elements.
func Render(ch Channel, episodes []Episode) ([]byte, error) {
	title := strings.TrimSpace(ch.Title)
	if title == "" {
		return nil, errors.New("channel title is required")
	}

	baseURL, err := normalizeBaseURL(ch.PublicBaseURL)
	if err != nil {
		return nil, err
	}

	link := strings.TrimSpace(ch.Link)
	if link == "" {
		link = baseURL
	}

	language := strings.TrimSpace(ch.Language)
	if language == "" {
		language = "en"
	}

	buildDate := ch.LastBuildDate
	if buildDate.IsZero() {
		buildDate = time.Now().UTC()
	}

	sorted := slices.Clone(episodes)
	slices.SortFunc(sorted, func(a, b Episode) int {
		if c := b.PublishedAt.UTC().Compare(a.PublishedAt.UTC()); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})

	items := make([]rssItem, 0, len(sorted))
	for _, ep := range sorted {
		item := rssItem{
			Title:       ep.Title,
			Description: ep.Description,
			Link:        strings.TrimSpace(ep.Link),
			GUID: rssGUID{
				IsPermaLink: "false",
				Value:       ep.ID,
			},
			PubDate: ep.PublishedAt.UTC().Format(time.RFC1123Z),
			Enclosure: rssEnclosure{
				URL:    baseURL + "/episodes/" + url.PathEscape(ep.ID) + ".mp3",
				Length: ep.SizeBytes,
				Type:   "audio/mpeg",
			},
			ItunesDuration: ep.DurationSeconds,
		}
		if ep.Explicit != nil {
			item.ItunesExplicit = strconv.FormatBool(*ep.Explicit)
		}
		items = append(items, item)
	}

	var image *itunesImg
	if imgURL := strings.TrimSpace(ch.ImageURL); imgURL != "" {
		image = &itunesImg{Href: imgURL}
	}

	doc := rssDocument{
		Version:      "2.0",
		XmlnsItunes:  itunesNamespace,
		XmlnsAtom:    atomNamespace,
		XmlnsPodcast: podcastNamespace,
		Channel: rssChannel{
			Title:         title,
			Description:   ch.Description,
			Link:          link,
			Language:      language,
			LastBuildDate: buildDate.UTC().Format(time.RFC1123Z),
			AtomLink: atomLink{
				Href: baseURL + "/feed.xml",
				Rel:  "self",
				Type: "application/rss+xml",
			},
			ItunesBlock:    "yes",
			PodcastLocked:  "yes",
			ItunesAuthor:   strings.TrimSpace(ch.Author),
			ItunesImage:    image,
			ItunesExplicit: strconv.FormatBool(ch.Explicit),
			Items:          items,
		},
	}

	body, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	buf.Grow(len(xml.Header) + len(body) + 1)
	buf.WriteString(xml.Header)
	buf.Write(body)
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

func normalizeBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("channel public base URL is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("channel public base URL is invalid: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("channel public base URL must be an http:// or https:// URL with a host")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(trimmed, "#") {
		return "", errors.New("channel public base URL must not include a query string or fragment")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	return u.String(), nil
}
