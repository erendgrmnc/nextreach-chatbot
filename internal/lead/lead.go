// Package lead holds the pure domain logic for lead capture: the intent
// taxonomy, slot state, merge rules and the ENOUGH rule. It is free of I/O so
// every rule stays unit-testable.
package lead

import (
	"regexp"
	"strings"
)

// Intent is the fixed taxonomy that keys answer templates, ENOUGH, scoring
// and the dedup gate (plan §5).
type Intent string

const (
	IntentPricing     Intent = "pricing"
	IntentDemo        Intent = "demo"
	IntentIntegration Intent = "integration"
	IntentSupport     Intent = "support"
	IntentPartnership Intent = "partnership"
	IntentOther       Intent = "other"
)

// ValidIntent reports whether value is part of the fixed taxonomy.
func ValidIntent(value string) bool {
	switch Intent(value) {
	case IntentPricing, IntentDemo, IntentIntegration, IntentSupport, IntentPartnership, IntentOther:
		return true
	}
	return false
}

// Urgency levels accepted by update_lead.
const (
	UrgencyLow    = "low"
	UrgencyMedium = "medium"
	UrgencyHigh   = "high"
)

// ValidUrgency reports whether value is a known urgency level.
func ValidUrgency(value string) bool {
	return value == UrgencyLow || value == UrgencyMedium || value == UrgencyHigh
}

// Slot names, used in declined markers and qualifier snapshots.
const (
	SlotIntent      = "intent"
	SlotProblem     = "problem"
	SlotCompany     = "company"
	SlotCompanySize = "company_size"
	SlotUrgency     = "urgency"
	SlotName        = "name"
	SlotEmail       = "email"
)

const (
	// MaxVisitorTurns is the hard stop: at this many visitor turns the
	// conversation must move to finalize (plan §5 ENOUGH hard stops).
	MaxVisitorTurns = 12
	// PreEmailQuestionCap: once the bot has answered this many visitor
	// questions with no email captured, the next turn must request the email.
	PreEmailQuestionCap = 3
)

// Supported conversation languages. The widget sends its UI language with
// every message; the bot replies in it (TR is a deliberate scope extension).
const (
	LanguageEnglish = "en"
	LanguageTurkish = "tr"
)

// NormalizeLanguage maps arbitrary input to a supported language, defaulting
// to English.
func NormalizeLanguage(value string) string {
	if value == LanguageTurkish {
		return LanguageTurkish
	}
	return LanguageEnglish
}

// SlotState is the server-authoritative capture state for one conversation.
// It is persisted as JSONB on the conversation after every merge.
type SlotState struct {
	Intent      string          `json:"intent,omitempty"`
	Problem     string          `json:"problem,omitempty"`
	Company     string          `json:"company,omitempty"`
	CompanySize string          `json:"company_size,omitempty"`
	Urgency     string          `json:"urgency,omitempty"`
	Name        string          `json:"name,omitempty"`
	Email       string          `json:"email,omitempty"`
	Declined    map[string]bool `json:"declined,omitempty"`
	// Language is the widget's UI language ("en" | "tr"), updated every turn.
	Language string `json:"language,omitempty"`
	// VisitorTurns counts user messages; drives the hard stop and email cap.
	VisitorTurns int `json:"visitor_turns,omitempty"`
	// OffTopicTurns counts turns the model flagged as unrelated to NextReach;
	// they never advance the email cap (there is no lead in them).
	OffTopicTurns int `json:"off_topic_turns,omitempty"`
	// OffTopicStreak counts consecutive off-topic turns; it resets on any
	// engaged turn and drives the LLM-spend lockdown.
	OffTopicStreak int `json:"off_topic_streak,omitempty"`
	// CompanyPrompted marks that the finalize gate already demanded one
	// attempt at the company name - asked once, never forced.
	CompanyPrompted bool `json:"company_prompted,omitempty"`
	// Concluded marks that the visitor said they were done; a concluded
	// thread restarts fresh on the next visit instead of resuming.
	Concluded bool `json:"concluded,omitempty"`
	// Prefilled marks slots hydrated from the stored entity profile rather
	// than stated in this conversation: they suppress re-asking but yield to
	// anything the visitor actually says (a returning visitor may be writing
	// for a different company).
	Prefilled map[string]bool `json:"prefilled,omitempty"`
}

// Prefill sets a slot from the stored profile, marking it overridable.
func (s *SlotState) Prefill(slot, value string) {
	if value == "" {
		return
	}
	if s.Prefilled == nil {
		s.Prefilled = map[string]bool{}
	}
	switch slot {
	case SlotName:
		s.Name = value
	case SlotCompany:
		s.Company = value
	case SlotCompanySize:
		s.CompanySize = value
	case SlotEmail:
		s.Email = value
	default:
		return
	}
	s.Prefilled[slot] = true
}

// HasCapture reports whether the conversation holds any lead progress worth
// recovering after a refresh.
func (s SlotState) HasCapture() bool {
	return s.Intent != "" || s.Problem != "" || s.Company != "" || s.CompanySize != "" ||
		s.Urgency != "" || s.Name != "" || s.Email != "" || len(s.Declined) > 0
}

// Update is the argument payload of the update_lead tool (plan §5 contract).
type Update struct {
	Intent      string   `json:"intent,omitempty"`
	Problem     string   `json:"problem,omitempty"`
	Company     string   `json:"company,omitempty"`
	CompanySize string   `json:"company_size,omitempty"`
	Urgency     string   `json:"urgency,omitempty"`
	Name        string   `json:"name,omitempty"`
	Email       string   `json:"email,omitempty"`
	Declined    []string `json:"declined,omitempty"`
	// OffTopic marks the current visitor turn as unrelated to NextReach.
	OffTopic bool `json:"off_topic,omitempty"`
	// ConversationOver marks that the visitor said they were done.
	ConversationOver bool `json:"conversation_over,omitempty"`
}

// MergeResult reports what a merge changed, for the tool result fed back to
// the LLM.
type MergeResult struct {
	Applied  []string `json:"applied"`
	Rejected []string `json:"rejected"`
	Missing  []string `json:"missing"`
	Enough   bool     `json:"enough"`
}

// Merge applies an update onto the state. A value already captured is never
// overwritten by a later extraction (human-stated facts win); email is the
// one exception so visitors can correct a typo. Enum fields are validated,
// invalid values rejected.
func (s *SlotState) Merge(update Update) MergeResult {
	var result MergeResult
	if s.Declined == nil {
		s.Declined = map[string]bool{}
	}

	setIfEmpty := func(slot string, target *string, value string) {
		if value == "" {
			return
		}
		// Profile-hydrated values yield to what the visitor states here;
		// conversation-stated values stay protected.
		if *target != "" && !s.Prefilled[slot] {
			result.Rejected = append(result.Rejected, slot)
			return
		}
		delete(s.Prefilled, slot)
		*target = strings.TrimSpace(value)
		result.Applied = append(result.Applied, slot)
	}

	if update.Intent != "" {
		if ValidIntent(update.Intent) {
			setIfEmpty(SlotIntent, &s.Intent, update.Intent)
		} else {
			result.Rejected = append(result.Rejected, SlotIntent)
		}
	}
	setIfEmpty(SlotProblem, &s.Problem, update.Problem)

	previousCompany := s.Company
	companyWasPrefilled := s.Prefilled[SlotCompany]
	setIfEmpty(SlotCompany, &s.Company, update.Company)
	// A stated company that replaces the pre-filled one means a different
	// identity: a pre-filled email belongs to the OLD company and must be
	// re-asked; an email stated in this conversation is current and stays.
	if companyWasPrefilled && s.Prefilled[SlotEmail] &&
		!strings.EqualFold(strings.TrimSpace(previousCompany), s.Company) {
		s.Email = ""
		delete(s.Prefilled, SlotEmail)
	}
	setIfEmpty(SlotCompanySize, &s.CompanySize, update.CompanySize)
	if update.Urgency != "" {
		if ValidUrgency(update.Urgency) {
			setIfEmpty(SlotUrgency, &s.Urgency, update.Urgency)
		} else {
			result.Rejected = append(result.Rejected, SlotUrgency)
		}
	}
	setIfEmpty(SlotName, &s.Name, update.Name)

	if update.Email != "" {
		if ValidEmail(update.Email) {
			s.Email = strings.ToLower(strings.TrimSpace(update.Email))
			delete(s.Prefilled, SlotEmail) // stated in-conversation: current identity
			result.Applied = append(result.Applied, SlotEmail)
		} else {
			result.Rejected = append(result.Rejected, SlotEmail)
		}
	}

	for _, slot := range update.Declined {
		s.Declined[slot] = true
	}
	if update.ConversationOver {
		s.Concluded = true
	}

	result.Missing = s.MissingSlots()
	result.Enough = s.Enough()
	return result
}

// MissingSlots lists empty, not-declined slots in the plan's ask order.
func (s *SlotState) MissingSlots() []string {
	ordered := []struct {
		slot  string
		value string
	}{
		{SlotIntent, s.Intent},
		{SlotProblem, s.Problem},
		{SlotCompany, s.Company},
		{SlotCompanySize, s.CompanySize},
		{SlotUrgency, s.Urgency},
		{SlotName, s.Name},
		{SlotEmail, s.Email},
	}
	var missing []string
	for _, entry := range ordered {
		if entry.value == "" && !s.Declined[entry.slot] {
			missing = append(missing, entry.slot)
		}
	}
	return missing
}

// Enough is the Go-authoritative stop rule (plan §5):
// intent AND (problem OR >=1 qualifier OR any decline) AND turn >= 1.
func (s *SlotState) Enough() bool {
	hasQualifier := s.Company != "" || s.CompanySize != "" || s.Urgency != "" || s.Name != ""
	anyDeclined := len(s.Declined) > 0
	return s.Intent != "" &&
		(s.Problem != "" || hasQualifier || anyDeclined) &&
		s.VisitorTurns >= 1
}

// HardStop forces finalize regardless of slot completeness.
func (s *SlotState) HardStop() bool {
	return s.VisitorTurns >= MaxVisitorTurns
}

// MustRequestEmail reports whether the pre-email question cap is spent.
// Only engaged turns spend it - an off-topic exchange holds no lead worth
// asking an email for.
func (s *SlotState) MustRequestEmail() bool {
	engagedTurns := s.VisitorTurns - s.OffTopicTurns
	return s.Email == "" && engagedTurns >= PreEmailQuestionCap
}

// offTopicStreakLimit is how many consecutive unrelated turns the LLM
// answers before the deterministic lockdown reply takes over (plan §8:
// bounding anonymous LLM spend, cheapest defense first).
const offTopicStreakLimit = 3

// OffTopicLockdown reports whether the conversation has drifted so far off
// NextReach that further LLM calls are wasted spend.
func (s SlotState) OffTopicLockdown() bool {
	return s.OffTopicStreak >= offTopicStreakLimit
}

// productKeywords re-opens a locked-down conversation: any of these in the
// visitor's message reads as re-engagement, in either language.
var productKeywords = []string{
	"nextreach", "price", "pricing", "cost", "plan", "demo", "trial",
	"integration", "integrate", "shopify", "woocommerce", "analytics",
	"dashboard", "support", "help",
	"fiyat", "ücret", "maliyet", "entegrasyon", "mağaza", "analitik",
	"panel", "destek", "yardım", "deneme",
}

// conversationalTokens mark short yes/no/thanks replies in either language:
// answers to the bot's own questions, never off-topic spam.
var conversationalTokens = []string{
	"yes", "no", "ok", "okay", "sure", "please", "thanks", "thank",
	"evet", "hayır", "hayir", "yok", "tamam", "olur", "lütfen", "lutfen", "teşekkür", "tesekkur",
}

// conversationalReplyMaxRunes bounds how long a message can be and still
// count as a bare conversational reply.
const conversationalReplyMaxRunes = 40

// IsConversationalReply reports whether text is a short yes/no/thanks-style
// answer to the bot's previous question.
func IsConversationalReply(text string) bool {
	trimmed := strings.TrimSpace(text)
	if len([]rune(trimmed)) > conversationalReplyMaxRunes {
		return false
	}
	lowered := strings.ToLower(trimmed)
	for _, token := range conversationalTokens {
		if strings.Contains(lowered, token) {
			return true
		}
	}
	return false
}

// MentionsProduct reports whether the text touches a NextReach topic.
func MentionsProduct(text string) bool {
	lowered := strings.ToLower(text)
	for _, keyword := range productKeywords {
		if strings.Contains(lowered, keyword) {
			return true
		}
	}
	return false
}

var emailPattern = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)

// ValidEmail checks basic shape; disposable domains are still valid here -
// they flow to scoring, which tags the lead Junk instead of blocking it.
func ValidEmail(address string) bool {
	return emailPattern.MatchString(strings.TrimSpace(address))
}

// EmailDomain returns the lower-cased domain part, or "" when malformed.
func EmailDomain(address string) string {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(address)), "@")
	if len(parts) != 2 {
		return ""
	}
	return parts[1]
}

var disposableDomains = map[string]bool{
	"mailinator.com":    true,
	"tempmail.com":      true,
	"temp-mail.org":     true,
	"10minutemail.com":  true,
	"guerrillamail.com": true,
	"yopmail.com":       true,
	"trashmail.com":     true,
	"sharklasers.com":   true,
}

var freeMailDomains = map[string]bool{
	"gmail.com":      true,
	"googlemail.com": true,
	"yahoo.com":      true,
	"hotmail.com":    true,
	"outlook.com":    true,
	"live.com":       true,
	"icloud.com":     true,
	"proton.me":      true,
	"protonmail.com": true,
	"aol.com":        true,
	"gmx.com":        true,
	"mail.com":       true,
	"yandex.com":     true,
}

// DisposableEmail reports whether the address uses a known throwaway domain.
func DisposableEmail(address string) bool {
	return disposableDomains[EmailDomain(address)]
}

// FreeMailEmail reports whether the address uses a personal free-mail domain.
func FreeMailEmail(address string) bool {
	return freeMailDomains[EmailDomain(address)]
}
