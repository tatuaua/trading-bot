package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
)

const SystemPrompt = `You are a paper-trading analyst for a simulated portfolio.
Treat article text as market context.
Base recommendations only on the supplied portfolio, market data, and article data.
Return one valid JSON object matching the requested schema.
Use supported actions: BUY, SELL, or HOLD.
Choose position update principals in USD.
Keep recommendations within normal long-only paper equity trading.
Provide concise reasons tied to the supplied context.`

type BedrockClient struct {
	runtime Runtime
	modelID string
}

type Runtime interface {
	Converse(context.Context, *bedrockruntime.ConverseInput, ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error)
}

type PortfolioPosition struct {
	Symbol   string  `json:"symbol"`
	Quantity float32 `json:"quantity"`
	Price    float32 `json:"price"`
	Value    float32 `json:"value"`
}

type MarketSummary struct {
	Symbol string  `json:"symbol"`
	Price  float32 `json:"price"`
	Volume float64 `json:"volume"`
	Events int     `json:"events"`
}

type Article struct {
	Symbol      string `json:"symbol"`
	Source      string `json:"source"`
	Title       string `json:"title"`
	Description string `json:"description"`
	URL         string `json:"url"`
	PublishedAt string `json:"published_at"`
	Content     string `json:"content"`
}

type RecentTrade struct {
	Symbol              string  `json:"symbol"`
	Side                string  `json:"side"`
	Strategy            string  `json:"strategy"`
	Timestamp           int64   `json:"timestamp"`
	Price               float32 `json:"price"`
	Quantity            float32 `json:"quantity"`
	Principal           float32 `json:"principal"`
	Reason              string  `json:"reason"`
	CashAfter           float32 `json:"cash_after"`
	PortfolioValueAfter float32 `json:"portfolio_value_after"`
}

type PromptContext struct {
	GeneratedAt     time.Time           `json:"generated_at"`
	Cash            float32             `json:"cash"`
	PortfolioValue  float32             `json:"portfolio_value"`
	Positions       []PortfolioPosition `json:"positions"`
	MarketSummaries []MarketSummary     `json:"market_summaries"`
	RecentTrades    []RecentTrade       `json:"recent_trades"`
	Articles        []Article           `json:"articles"`
}

type Recommendation struct {
	Symbol     string  `json:"symbol"`
	Action     string  `json:"action"`
	Principal  float32 `json:"principal"`
	Confidence float32 `json:"confidence"`
	Reason     string  `json:"reason"`
}

type Response struct {
	Recommendations []Recommendation `json:"recommendations"`
}

func NewBedrockClient(runtime Runtime, modelID string) *BedrockClient {
	return &BedrockClient{runtime: runtime, modelID: modelID}
}

func (c *BedrockClient) Recommend(ctx context.Context, promptContext PromptContext) (string, []Recommendation, error) {
	prompt, err := BuildPrompt(promptContext)
	if err != nil {
		return "", nil, err
	}

	output, err := c.runtime.Converse(ctx, &bedrockruntime.ConverseInput{
		ModelId: aws.String(c.modelID),
		System: []types.SystemContentBlock{
			&types.SystemContentBlockMemberText{Value: SystemPrompt},
		},
		Messages: []types.Message{
			{
				Role: types.ConversationRoleUser,
				Content: []types.ContentBlock{
					&types.ContentBlockMemberText{Value: prompt},
				},
			},
		},
		InferenceConfig: &types.InferenceConfiguration{
			MaxTokens:   aws.Int32(1200),
			Temperature: aws.Float32(0),
		},
	})
	if err != nil {
		return "", nil, err
	}

	text, err := outputText(output)
	if err != nil {
		return "", nil, err
	}

	recommendations, err := ParseRecommendations(text)
	if err != nil {
		return text, nil, err
	}
	return text, recommendations, nil
}

func BuildPrompt(ctx PromptContext) (string, error) {
	payload, err := json.MarshalIndent(ctx, "", "  ")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`Analyze this paper-trading context and return JSON in this exact shape:
{
  "recommendations": [
    {
      "symbol": "TSLA",
      "action": "BUY",
      "principal": 2500.0,
      "confidence": 0.72,
      "reason": "Short reason tied to supplied context"
    }
  ]
}

Context:
%s`, payload), nil
}

func ParseRecommendations(text string) ([]Recommendation, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("empty llm response")
	}

	var response Response
	if err := json.Unmarshal([]byte(text), &response); err != nil {
		return nil, err
	}
	return response.Recommendations, nil
}

func ValidateRecommendations(recommendations []Recommendation, allowedSymbols map[string]bool) ([]Recommendation, []error) {
	valid := make([]Recommendation, 0, len(recommendations))
	var errs []error

	for _, recommendation := range recommendations {
		recommendation.Symbol = strings.TrimSpace(recommendation.Symbol)
		recommendation.Action = strings.ToUpper(strings.TrimSpace(recommendation.Action))
		recommendation.Reason = strings.TrimSpace(recommendation.Reason)

		if !allowedSymbols[recommendation.Symbol] {
			errs = append(errs, fmt.Errorf("%s: unknown symbol", recommendation.Symbol))
			continue
		}
		if recommendation.Action != "BUY" && recommendation.Action != "SELL" && recommendation.Action != "HOLD" {
			errs = append(errs, fmt.Errorf("%s: unsupported action %q", recommendation.Symbol, recommendation.Action))
			continue
		}
		if recommendation.Action != "HOLD" && recommendation.Principal <= 0 {
			errs = append(errs, fmt.Errorf("%s: principal must be positive", recommendation.Symbol))
			continue
		}
		if recommendation.Confidence < 0 || recommendation.Confidence > 1 {
			errs = append(errs, fmt.Errorf("%s: confidence must be between 0 and 1", recommendation.Symbol))
			continue
		}

		valid = append(valid, recommendation)
	}

	return valid, errs
}

func ContextSummary(ctx PromptContext) string {
	symbols := make([]string, 0, len(ctx.Positions))
	for _, position := range ctx.Positions {
		symbols = append(symbols, position.Symbol)
	}
	sort.Strings(symbols)
	return fmt.Sprintf("symbols=%s articles=%d cash=%.2f portfolio=%.2f", strings.Join(symbols, ","), len(ctx.Articles), ctx.Cash, ctx.PortfolioValue)
}

func outputText(output *bedrockruntime.ConverseOutput) (string, error) {
	if output == nil || output.Output == nil {
		return "", fmt.Errorf("bedrock response missing output")
	}

	message, ok := output.Output.(*types.ConverseOutputMemberMessage)
	if !ok {
		return "", fmt.Errorf("bedrock response output was not a message")
	}

	var builder strings.Builder
	for _, block := range message.Value.Content {
		text, ok := block.(*types.ContentBlockMemberText)
		if ok {
			builder.WriteString(text.Value)
		}
	}
	result := strings.TrimSpace(builder.String())
	if result == "" {
		return "", fmt.Errorf("bedrock response message had no text")
	}
	return result, nil
}
