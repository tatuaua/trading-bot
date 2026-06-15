package llm

import (
	"strings"
	"testing"
)

func TestParseRecommendations(t *testing.T) {
	recommendations, err := ParseRecommendations(`{
		"recommendations": [
			{"symbol":"TSLA","action":"BUY","principal":2500,"confidence":0.72,"reason":"news momentum"}
		]
	}`)
	if err != nil {
		t.Fatalf("ParseRecommendations returned error: %v", err)
	}
	if len(recommendations) != 1 || recommendations[0].Symbol != "TSLA" || recommendations[0].Principal != 2500 {
		t.Fatalf("unexpected recommendations: %+v", recommendations)
	}
}

func TestParseRecommendationsRejectsMalformedJSON(t *testing.T) {
	if _, err := ParseRecommendations(`not json`); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestValidateRecommendations(t *testing.T) {
	valid, errs := ValidateRecommendations([]Recommendation{
		{Symbol: "TSLA", Action: "buy", Principal: 100, Confidence: 0.5, Reason: "ok"},
		{Symbol: "MSFT", Action: "BUY", Principal: 100, Confidence: 0.5, Reason: "unknown"},
		{Symbol: "TSLA", Action: "WAIT", Principal: 100, Confidence: 0.5, Reason: "bad action"},
		{Symbol: "TSLA", Action: "SELL", Principal: 0, Confidence: 0.5, Reason: "bad principal"},
	}, map[string]bool{"TSLA": true})

	if len(valid) != 1 {
		t.Fatalf("expected 1 valid recommendation, got %+v", valid)
	}
	if valid[0].Action != "BUY" {
		t.Fatalf("expected action normalized to BUY, got %q", valid[0].Action)
	}
	if len(errs) != 3 {
		t.Fatalf("expected 3 validation errors, got %d", len(errs))
	}
}

func TestSystemPromptUsesAffirmativeInstructions(t *testing.T) {
	lower := strings.ToLower(SystemPrompt)
	for _, disallowed := range []string{"do not", "don't", "never", "no "} {
		if strings.Contains(lower, disallowed) {
			t.Fatalf("system prompt contains %q: %s", disallowed, SystemPrompt)
		}
	}
}
