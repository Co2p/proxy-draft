package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const claudeAPIURL = "https://api.anthropic.com/v1/messages"
const claudeModel = "claude-opus-4-6"

var claudeHTTPClient = &http.Client{Timeout: 60 * time.Second}

// claudeEnabled reports whether an API key is configured.
func claudeEnabled() bool {
	return os.Getenv("ANTHROPIC_API_KEY") != ""
}

// claudeRequest / claudeResponse are minimal structs for the Messages API.
type claudeRequest struct {
	Model     string           `json:"model"`
	MaxTokens int              `json:"max_tokens"`
	Messages  []claudeMessage  `json:"messages"`
}

type claudeMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type claudeResponse struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// claudeBoosterSelection holds the card names Claude chose.
type claudeBoosterSelection struct {
	Commons   []string `json:"commons"`
	Uncommons []string `json:"uncommons"`
	Rare      string   `json:"rare"`
	Land      string   `json:"land"`
}

// claudeSelectBooster asks Claude to curate a thematic booster pack.
// Returns nil, nil when ANTHROPIC_API_KEY is not set, so callers can fall
// back to random selection transparently.
func claudeSelectBooster(ctx context.Context, setCode string, commons, uncommons, raresMythics, lands []ScryfallCard) ([]ScryfallCard, error) {
	apiKey := os.Getenv("ANTHROPIC_API_KEY")
	if apiKey == "" {
		return nil, nil
	}

	prompt := buildSelectionPrompt(setCode, commons, uncommons, raresMythics, lands)

	reqBody, err := json.Marshal(claudeRequest{
		Model:     claudeModel,
		MaxTokens: 1024,
		Messages:  []claudeMessage{{Role: "user", Content: prompt}},
	})
	if err != nil {
		return nil, fmt.Errorf("marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, claudeAPIURL, bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("content-type", "application/json")

	resp, err := claudeHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}

	var cr claudeResponse
	if err := json.Unmarshal(body, &cr); err != nil {
		return nil, fmt.Errorf("unmarshal response: %w", err)
	}
	if cr.Error != nil {
		return nil, fmt.Errorf("claude API error: %s", cr.Error.Message)
	}

	// Extract JSON from the response text.
	var sel claudeBoosterSelection
	for _, block := range cr.Content {
		if block.Type != "text" {
			continue
		}
		text := block.Text
		start := strings.Index(text, "{")
		end := strings.LastIndex(text, "}") + 1
		if start >= 0 && end > start {
			_ = json.Unmarshal([]byte(text[start:end]), &sel)
		}
	}

	return resolveClaudeSelection(sel, commons, uncommons, raresMythics, lands), nil
}

// buildSelectionPrompt formats the card pools into a compact prompt for Claude.
func buildSelectionPrompt(setCode string, commons, uncommons, raresMythics, lands []ScryfallCard) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "You are curating a Magic: The Gathering booster pack from set %q.\n", setCode)
	sb.WriteString("Pick a thematic, synergistic booster from the cards listed below.\n")
	sb.WriteString("Respond with ONLY valid JSON in exactly this format (no other text):\n")
	sb.WriteString(`{"commons":["Name1","Name2","Name3","Name4","Name5","Name6","Name7","Name8","Name9"],"uncommons":["Name1","Name2","Name3"],"rare":"Name","land":"Name"}`)
	sb.WriteString("\n\nCOMMONS:\n")
	for _, c := range commons {
		fmt.Fprintf(&sb, "- %s (%s)\n", c.Name, c.TypeLine)
	}
	sb.WriteString("\nUNCOMMONS:\n")
	for _, c := range uncommons {
		fmt.Fprintf(&sb, "- %s (%s)\n", c.Name, c.TypeLine)
	}
	sb.WriteString("\nRARES/MYTHICS:\n")
	for _, c := range raresMythics {
		fmt.Fprintf(&sb, "- %s (%s)\n", c.Name, c.TypeLine)
	}
	if len(lands) > 0 {
		sb.WriteString("\nBASIC LANDS:\n")
		for _, c := range lands {
			fmt.Fprintf(&sb, "- %s (%s)\n", c.Name, c.TypeLine)
		}
	}
	return sb.String()
}

// resolveClaudeSelection maps Claude's chosen card names back to ScryfallCard
// objects. Any slots Claude didn't fill (or named incorrectly) are padded with
// random picks so the booster always has the correct distribution.
func resolveClaudeSelection(sel claudeBoosterSelection, commons, uncommons, raresMythics, lands []ScryfallCard) []ScryfallCard {
	findByName := func(pool []ScryfallCard, name string) *ScryfallCard {
		want := strings.ToLower(strings.TrimSpace(name))
		for i := range pool {
			if strings.ToLower(pool[i].Name) == want {
				return &pool[i]
			}
		}
		return nil
	}

	result := make([]ScryfallCard, 0, totalBoosterSize)
	used := make(map[string]bool)

	// Commons (need 9).
	for _, name := range sel.Commons {
		if len(result) >= numCommons {
			break
		}
		if c := findByName(commons, name); c != nil && !used[c.ID] {
			result = append(result, *c)
			used[c.ID] = true
		}
	}
	for len(result) < numCommons {
		picks := getRandomCards(commons, numCommons-len(result))
		for _, c := range picks {
			if !used[c.ID] {
				result = append(result, c)
				used[c.ID] = true
			} else {
				result = append(result, c) // allow duplicate as last resort
			}
			if len(result) == numCommons {
				break
			}
		}
	}

	// Uncommons (need 3).
	usedU := make(map[string]bool)
	for _, name := range sel.Uncommons {
		if len(result) >= numCommons+numUncommons {
			break
		}
		if c := findByName(uncommons, name); c != nil && !usedU[c.ID] {
			result = append(result, *c)
			usedU[c.ID] = true
		}
	}
	for len(result) < numCommons+numUncommons {
		result = append(result, getRandomCards(uncommons, numCommons+numUncommons-len(result))...)
	}

	// Rare/mythic (need 1).
	if c := findByName(raresMythics, sel.Rare); c != nil {
		result = append(result, *c)
	} else if picks := getRandomCards(raresMythics, 1); len(picks) > 0 {
		result = append(result, picks[0])
	}

	// Basic land (need 1).
	if len(lands) > 0 {
		if c := findByName(lands, sel.Land); c != nil {
			result = append(result, *c)
		} else if picks := getRandomCards(lands, 1); len(picks) > 0 {
			result = append(result, picks[0])
		}
	}

	return result
}
