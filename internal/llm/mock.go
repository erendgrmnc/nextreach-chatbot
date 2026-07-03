package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// MockProvider is the keyless adapter: a deterministic state machine that
// exercises the real tool loop (search_kb -> update_lead -> finalize_lead) so
// the whole pipeline runs and demos without an API key. English and Turkish.
type MockProvider struct{}

// NewMock returns the keyless provider.
func NewMock() *MockProvider { return &MockProvider{} }

// Name identifies the provider in logs.
func (m *MockProvider) Name() string { return "mock" }

// turkishMarker matches the orchestrator's language nudge; it is how the
// scripted adapter knows which locale to speak.
const turkishMarker = "Respond in Turkish"

// enrichMarker matches the orchestrator's enrichment prompt, so the keyless
// adapter exercises the post-commit CRM-note pipeline too.
const enrichMarker = "internal CRM notes"

var mockEmailPattern = regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)

// mockIntentPriority fixes the match order when a message hits several
// intents' keywords — iterating the map directly made detection, and
// therefore the dedup gate, nondeterministic. Support outranks integration so
// "our integration is broken" reads as a support issue, not a sales inquiry;
// pricing stays first so "does the price include support" stays pricing.
var mockIntentPriority = []string{"pricing", "support", "integration", "demo"}

var mockIntentKeywords = map[string][]string{
	"pricing":     {"price", "pricing", "cost", "how much", "plan", "fee", "fiyat", "ücret", "ne kadar", "maliyet"},
	"integration": {"integration", "integrate", "shopify", "woocommerce", "api", "connect", "webshop", "entegrasyon", "bağla"},
	"demo":        {"demo", "trial", "try", "see it", "deneme"},
	"support":     {"support", "help", "issue", "problem with", "broken", "bug", "not working", "down", "outage", "fix", "destek", "yardım", "sorun", "çalışmıyor", "hata", "arıza"},
}

// mockLocale holds the scripted copy for one language.
type mockLocale struct {
	questions     map[string]string
	ack           string
	done          string
	almost        string
	abstain       string
	confirm       string
	enrichSummary string
	enrichReply   string
}

var mockLocales = map[string]mockLocale{
	"en": {
		questions: map[string]string{
			"problem":      "Out of curiosity, what's prompting this - what are you hoping to solve?",
			"company":      "Which company are you with?",
			"company_size": "Roughly how big is the team?",
			"urgency":      "How soon are you looking to get started?",
			"name":         "And who am I speaking with?",
			"email":        "So the team can follow up properly - what's your work email?",
		},
		ack:     "Got it, thanks! ",
		done:    "All set - I've passed this to our team and they'll reach out shortly. Thanks for the chat!",
		almost:  "Almost there - ",
		abstain: "I don't want to guess on that - I'll flag it for the team to answer directly.",
		confirm:       "Got everything, thanks! Would you like to add anything before I send this to our team, or shall I submit it now?",
		enrichSummary: "The visitor described their store and asked how NextReach fits their sales-data needs; details are in the transcript. Next step: reply by email and offer a 30-minute demo tailored to their setup.",
		enrichReply:   "Hi! Thanks for chatting with Nex about NextReach. Based on what you shared, our dashboards can help you read your sales data and plan growth. Would a 30-minute demo tailored to your store work for you this week? [REP NAME]",
	},
	"tr": {
		questions: map[string]string{
			"problem":      "Merak ettim - sizi buraya getiren neydi, neyi çözmek istiyorsunuz?",
			"company":      "Hangi şirkettensiniz?",
			"company_size": "Ekibiniz yaklaşık kaç kişi?",
			"urgency":      "Ne kadar sürede başlamak istiyorsunuz?",
			"name":         "Peki, kiminle görüşüyorum?",
			"email":        "Ekibin size doğru şekilde dönebilmesi için - iş e-postanız nedir?",
		},
		ack:     "Anladım, teşekkürler! ",
		done:    "Harika - talebinizi ekibimize ilettim, kısa süre içinde size ulaşacaklar. Görüşmek üzere!",
		almost:  "Neredeyse tamam - ",
		abstain: "Bu konuda tahmin yürütmek istemem - ekibimize iletiyorum, size doğrudan yanıt verecekler.",
		confirm:       "Her şey tamam, teşekkürler! Ekibimize göndermeden önce eklemek istediğiniz bir şey var mı, yoksa hemen ileteyim mi?",
		enrichSummary: "Ziyaretçi mağazasını anlattı ve NextReach'in satış verisi ihtiyaçlarına uyup uymadığını sordu; ayrıntılar konuşma dökümünde. Sonraki adım: e-postayla dönüş yapıp kurulumlarına özel 30 dakikalık bir demo önermek.",
		enrichReply:   "Merhaba! NextReach hakkında Nex ile sohbet ettiğiniz için teşekkürler. Paylaştıklarınıza göre panolarımız satış verilerinizi okumanıza ve büyümeyi planlamanıza yardımcı olabilir. Bu hafta mağazanıza özel 30 dakikalık bir demo uygun olur mu? [REP NAME]",
	},
}

// slotQuestionFragments identify which slot the assistant asked for last, in
// either language (unique substrings of the scripted questions above).
var slotQuestionFragments = map[string][]string{
	"company":      {"company are you with", "Hangi şirkettensiniz"},
	"company_size": {"big is the team", "kaç kişi"},
	"urgency":      {"How soon", "Ne kadar sürede"},
	"name":         {"who am I speaking with", "kiminle görüşüyorum"},
}

// mergeEcho mirrors lead.MergeResult; decoded from the update_lead tool result.
type mergeEcho struct {
	Applied []string `json:"applied"`
	Missing []string `json:"missing"`
	Enough  bool     `json:"enough"`
}

type finalizeEcho struct {
	Finalized bool   `json:"finalized"`
	Reason    string `json:"reason"`
}

// Chat advances the scripted conversation one provider round-trip at a time.
func (m *MockProvider) Chat(_ context.Context, request Request) (Response, error) {
	locale := localeFor(request)
	if strings.Contains(request.System, enrichMarker) {
		encoded, _ := json.Marshal(map[string]string{
			"summary":         locale.enrichSummary,
			"suggested_reply": locale.enrichReply,
		})
		return Response{Content: string(encoded)}, nil
	}
	lastUser := lastMessageOfRole(request.Messages, RoleUser)
	turnResults := toolResultsSinceLastUser(request.Messages)

	if response, done := m.replyAfterFinalize(locale, turnResults); done {
		return response, nil
	}
	if response, done := m.replyAfterUpdate(request, locale, turnResults); done {
		return response, nil
	}
	if response, done := m.replyAfterSearch(request, turnResults); done {
		return response, nil
	}
	return m.openTurn(request, lastUser), nil
}

func localeFor(request Request) mockLocale {
	if strings.Contains(request.System, turkishMarker) {
		return mockLocales["tr"]
	}
	return mockLocales["en"]
}

// openTurn handles the first provider call of a visitor turn.
func (m *MockProvider) openTurn(request Request, lastUser string) Response {
	if email := mockEmailPattern.FindString(lastUser); email != "" {
		return toolCallResponse(request, "update_lead", map[string]any{"email": email})
	}
	// Grounded intents answer from the KB templates, support included — a
	// "your product is broken" report must surface real contact details.
	if intent := detectIntent(lastUser); intent == "pricing" || intent == "integration" || intent == "support" {
		return toolCallResponse(request, "search_kb", map[string]any{"intent": intent, "query": lastUser})
	}
	return toolCallResponse(request, "update_lead", extractSlots(request, lastUser))
}

// replyAfterSearch follows a search_kb result with the slot extraction call.
func (m *MockProvider) replyAfterSearch(request Request, turnResults map[string]string) (Response, bool) {
	if _, searched := turnResults["search_kb"]; !searched {
		return Response{}, false
	}
	if _, updated := turnResults["update_lead"]; updated {
		return Response{}, false
	}
	lastUser := lastMessageOfRole(request.Messages, RoleUser)
	slots := extractSlots(request, lastUser)
	if intent := detectIntent(lastUser); intent != "" {
		slots["intent"] = intent
	}
	return toolCallResponse(request, "update_lead", slots), true
}

// replyAfterUpdate turns the merge result into either finalize or a text turn.
func (m *MockProvider) replyAfterUpdate(request Request, locale mockLocale, turnResults map[string]string) (Response, bool) {
	updateResult, updated := turnResults["update_lead"]
	if !updated {
		return Response{}, false
	}

	var merge mergeEcho
	_ = json.Unmarshal([]byte(updateResult), &merge)

	emailKnown := !contains(merge.Missing, "email")
	if merge.Enough && emailKnown {
		// The email turn ends in a confirmation question, never a finalize -
		// only a clear yes on a later turn submits (plan §3 confirmation).
		if contains(merge.Applied, "email") {
			return Response{Content: locale.confirm}, true
		}
		if isAffirmative(lastMessageOfRole(request.Messages, RoleUser)) {
			return toolCallResponse(request, "finalize_lead", map[string]any{"confirmed": true}), true
		}
		return Response{Content: locale.ack + locale.confirm}, true
	}

	var reply strings.Builder
	if searchResult, searched := turnResults["search_kb"]; searched {
		lastUser := lastMessageOfRole(request.Messages, RoleUser)
		if detectIntent(lastUser) == "support" {
			// Support routes to the support channel: answer with the grounded
			// contact details, never pull the visitor toward a sales lead.
			return Response{Content: kbAnswerFrom(locale, searchResult)}, true
		}
		reply.WriteString(kbAnswerFrom(locale, searchResult))
		reply.WriteString(" ")
	} else {
		reply.WriteString(locale.ack)
	}
	reply.WriteString(nextQuestion(request, locale, merge.Missing))
	return Response{Content: reply.String()}, true
}

// replyAfterFinalize closes the conversation after the finalize tool ran.
func (m *MockProvider) replyAfterFinalize(locale mockLocale, turnResults map[string]string) (Response, bool) {
	finalizeResult, finalized := turnResults["finalize_lead"]
	if !finalized {
		return Response{}, false
	}
	var echo finalizeEcho
	_ = json.Unmarshal([]byte(finalizeResult), &echo)
	if echo.Finalized {
		return Response{Content: locale.done}, true
	}
	if strings.Contains(echo.Reason, "company") {
		return Response{Content: locale.almost + locale.questions["company"]}, true
	}
	return Response{Content: locale.almost + locale.questions["email"]}, true
}

func nextQuestion(request Request, locale mockLocale, missing []string) string {
	if strings.Contains(request.System, "must now ask for the visitor's work email") {
		return locale.questions["email"]
	}
	for _, slot := range missing {
		if slot == "intent" {
			continue // intent is inferred, not asked
		}
		if question, known := locale.questions[slot]; known {
			return question
		}
	}
	return locale.questions["email"]
}

// extractSlots maps the visitor's answer onto the slot the bot last asked for.
func extractSlots(request Request, lastUser string) map[string]any {
	slots := map[string]any{}
	trimmed := strings.TrimSpace(lastUser)

	switch slotLastAskedFor(request) {
	case "company":
		slots["company"] = trimmed
	case "company_size":
		slots["company_size"] = trimmed
	case "urgency":
		slots["urgency"] = urgencyFromText(trimmed)
	case "name":
		slots["name"] = trimmed
	default:
		slots["problem"] = trimmed
		if intent := detectIntent(lastUser); intent != "" {
			slots["intent"] = intent
		} else {
			slots["intent"] = "other"
		}
	}
	return slots
}

func slotLastAskedFor(request Request) string {
	lastAssistant := lastMessageOfRole(request.Messages, RoleAssistant)
	lowered := strings.ToLower(lastAssistant)
	for slot, fragments := range slotQuestionFragments {
		for _, fragment := range fragments {
			if strings.Contains(lowered, strings.ToLower(fragment)) {
				return slot
			}
		}
	}
	return ""
}

func urgencyFromText(text string) string {
	lowered := strings.ToLower(text)
	switch {
	case containsAny(lowered, "asap", "urgent", "now", "this week", "acil", "hemen", "bu hafta"):
		return "high"
	case containsAny(lowered, "month", "soon", "quarter", "ay", "yakında", "çeyrek"):
		return "medium"
	default:
		return "low"
	}
}

// isAffirmative recognizes the visitor agreeing to submit, in either language.
func isAffirmative(text string) bool {
	return containsAny(strings.ToLower(text),
		"yes", "yep", "sure", "okay", "ok", "send", "submit", "go ahead",
		"evet", "gönder", "ilet", "onayl", "tamam", "olur")
}

func detectIntent(text string) string {
	lowered := strings.ToLower(text)
	for _, intent := range mockIntentPriority {
		for _, keyword := range mockIntentKeywords[intent] {
			if strings.Contains(lowered, keyword) {
				return intent
			}
		}
	}
	return ""
}

func kbAnswerFrom(locale mockLocale, searchResult string) string {
	var parsed struct {
		Found   bool   `json:"found"`
		Content string `json:"content"`
	}
	_ = json.Unmarshal([]byte(searchResult), &parsed)
	if parsed.Found {
		return parsed.Content
	}
	return locale.abstain
}

func toolCallResponse(request Request, toolName string, args map[string]any) Response {
	encodedArgs, _ := json.Marshal(args)
	callID := fmt.Sprintf("mock-%s-%d", toolName, len(request.Messages))
	return Response{ToolCalls: []ToolCall{{ID: callID, Name: toolName, Args: encodedArgs}}}
}

func lastMessageOfRole(messages []Message, role string) string {
	for index := len(messages) - 1; index >= 0; index-- {
		if messages[index].Role == role {
			return messages[index].Content
		}
	}
	return ""
}

// toolResultsSinceLastUser maps tool name -> result content for the current
// visitor turn, so the mock knows where it is inside the loop.
func toolResultsSinceLastUser(messages []Message) map[string]string {
	results := map[string]string{}
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if message.Role == RoleUser {
			break
		}
		if message.Role == RoleTool {
			results[message.ToolName] = message.Content
		}
	}
	return results
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func containsAny(text string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}
