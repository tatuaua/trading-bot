package news

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const defaultBaseURL = "https://newsapi.org"

type Client struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
}

type Article struct {
	Source      string
	Author      string
	Title       string
	Description string
	URL         string
	PublishedAt time.Time
	Content     string
}

type SearchOptions struct {
	Query    string
	From     time.Time
	PageSize int
}

func NewClient(apiKey string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Client{apiKey: apiKey, baseURL: defaultBaseURL, httpClient: httpClient}
}

func NewClientWithBaseURL(apiKey string, baseURL string, httpClient *http.Client) *Client {
	client := NewClient(apiKey, httpClient)
	client.baseURL = baseURL
	return client
}

func (c *Client) Search(ctx context.Context, opts SearchOptions) ([]Article, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("NEWSAPI_KEY is not set")
	}
	if opts.Query == "" {
		return nil, fmt.Errorf("news query is empty")
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}

	endpoint, err := url.Parse(c.baseURL + "/v2/everything")
	if err != nil {
		return nil, err
	}
	query := endpoint.Query()
	query.Set("q", opts.Query)
	query.Set("from", opts.From.UTC().Format(time.RFC3339))
	query.Set("sortBy", "publishedAt")
	query.Set("language", "en")
	query.Set("pageSize", fmt.Sprintf("%d", opts.PageSize))
	endpoint.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var payload response
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || payload.Status == "error" {
		if payload.Message == "" {
			payload.Message = resp.Status
		}
		return nil, fmt.Errorf("newsapi request failed: %s", payload.Message)
	}

	articles := make([]Article, 0, len(payload.Articles))
	for _, raw := range payload.Articles {
		publishedAt, err := time.Parse(time.RFC3339, raw.PublishedAt)
		if err != nil {
			publishedAt = time.Time{}
		}
		articles = append(articles, Article{
			Source:      raw.Source.Name,
			Author:      raw.Author,
			Title:       raw.Title,
			Description: raw.Description,
			URL:         raw.URL,
			PublishedAt: publishedAt,
			Content:     raw.Content,
		})
	}
	return articles, nil
}

type response struct {
	Status   string       `json:"status"`
	Code     string       `json:"code"`
	Message  string       `json:"message"`
	Articles []rawArticle `json:"articles"`
}

type rawArticle struct {
	Source struct {
		Name string `json:"name"`
	} `json:"source"`
	Author      string `json:"author"`
	Title       string `json:"title"`
	Description string `json:"description"`
	URL         string `json:"url"`
	PublishedAt string `json:"publishedAt"`
	Content     string `json:"content"`
}
