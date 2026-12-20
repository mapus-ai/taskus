package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// GraphQL posts queries to the GitHub GraphQL endpoint.
type GraphQL struct {
	// URL is https://api.github.com/graphql.
	URL string
	// HTTP signs requests (Transport) and bounds them (Timeout).
	HTTP *http.Client
}

// RateLimit is the GraphQL budget GitHub reports with an answer when the
// query asks for `rateLimit { cost remaining limit resetAt }`.
type RateLimit struct {
	Cost      int       `json:"cost"`
	Remaining int       `json:"remaining"`
	Limit     int       `json:"limit"`
	ResetAt   time.Time `json:"resetAt"`
}

// Error is a GraphQL answer with errors.
type Error struct {
	Messages []string
}

func (e *Error) Error() string {
	return "graphql: " + strings.Join(e.Messages, "; ")
}

// maxAnswer bounds one answer: a page of 100 cards is about 100 KB.
const maxAnswer = 16 << 20

// Do runs the query and decodes "data" into out. A partial answer with
// errors is an error: the board must not be built from half of a page.
func (g *GraphQL) Do(ctx context.Context, query string, vars map[string]any, out any) error {
	return g.DoTolerant(ctx, query, vars, out)
}

// DoTolerant is Do that still decodes the answer when every error is of
// one of the tolerated types: nodes(ids:) answers null and NOT_FOUND for an
// item deleted since the webhook, and that is an answer, not a failure.
func (g *GraphQL) DoTolerant(ctx context.Context, query string, vars map[string]any, out any, tolerate ...string) error {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("graphql: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return fmt.Errorf("graphql: %w", err)
	}
	if len(data) > maxAnswer {
		return errors.New("graphql: answer too large")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("graphql: %s: %s", resp.Status, githubMessage(data))
	}
	var envelope struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("graphql: %w", err)
	}
	fatal := false
	for _, m := range envelope.Errors {
		if !slices.Contains(tolerate, m.Type) {
			fatal = true
		}
	}
	if fatal {
		e := &Error{}
		for _, m := range envelope.Errors {
			e.Messages = append(e.Messages, truncate(m.Message, 200))
		}
		return e
	}
	if len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return errors.New("graphql: empty answer")
	}
	return json.Unmarshal(envelope.Data, out)
}
