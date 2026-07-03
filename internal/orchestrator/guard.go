package orchestrator

import (
	"regexp"

	"nextreach/internal/lead"
)

// Handoff replies replace any ungrounded pricing claim (plan §5 guardrails).
const (
	handoffReplyEnglish = "I don't want to guess on that - I'll flag it for the team to answer directly. Is there anything else I can help with?"
	handoffReplyTurkish = "Bu konuda tahmin yürütmek istemem - ekibimize iletiyorum, size doğrudan yanıt verecekler. Başka yardımcı olabileceğim bir konu var mı?"
)

// handoffReplyFor picks the safe abstention reply in the visitor's language.
func handoffReplyFor(language string) string {
	if language == lead.LanguageTurkish {
		return handoffReplyTurkish
	}
	return handoffReplyEnglish
}

// Finalize confirmations replace the LLM's closing line when the provider
// fails after the ticket already committed - the lead outranks the prose.
const (
	finalizedReplyEnglish = "All set - I've passed this to our team and they'll reach out shortly. Thanks for the chat!"
	finalizedReplyTurkish = "Harika - talebinizi ekibimize ilettim, kısa süre içinde size ulaşacaklar. Görüşmek üzere!"
)

// finalizedReplyFor picks the deterministic closing line in the visitor's language.
func finalizedReplyFor(language string) string {
	if language == lead.LanguageTurkish {
		return finalizedReplyTurkish
	}
	return finalizedReplyEnglish
}

// Off-topic lockdown replies: served without an LLM call once the streak
// limit is hit, until a product keyword re-engages the conversation.
const (
	offTopicReplyEnglish = "I can only help with NextReach topics - pricing, integrations, demos or support. Is there anything about NextReach I can answer?"
	offTopicReplyTurkish = "Yalnızca NextReach konularında yardımcı olabilirim - fiyatlandırma, entegrasyonlar, demo veya destek. NextReach ile ilgili yanıtlayabileceğim bir şey var mı?"
)

// offTopicReplyFor picks the lockdown reply in the visitor's language.
func offTopicReplyFor(language string) string {
	if language == lead.LanguageTurkish {
		return offTopicReplyTurkish
	}
	return offTopicReplyEnglish
}

// Clarify replies replace an EMPTY model reply. The abstain wording would be
// wrong there: nothing was looked up and nothing needs flagging - the model
// simply produced no text, so ask the visitor to steer.
const (
	clarifyReplyEnglish = "Sorry, I lost my train of thought there. Could you tell me a bit more about what you're looking for? I can help with pricing, integrations, demos or the status of a request."
	clarifyReplyTurkish = "Kusura bakmayın, orada bir an duraksadım. Ne aradığınızı biraz daha anlatır mısınız? Fiyatlandırma, entegrasyonlar, demo veya bir talebin durumu konusunda yardımcı olabilirim."
)

// clarifyReplyFor picks the empty-reply recovery line in the visitor's language.
func clarifyReplyFor(language string) string {
	if language == lead.LanguageTurkish {
		return clarifyReplyTurkish
	}
	return clarifyReplyEnglish
}

// priceClaimPattern matches money amounts, currency-coded numbers, per-period
// prices and percentages - the claims that must come from the KB, never from
// the model's memory.
var priceClaimPattern = regexp.MustCompile(`(?i)([$€₺£]\s?\d)|(\d+\s?(usd|eur|try|gbp)\b)|(\d+\s?/\s?(mo|month|yr|year)\b)|(\d+(\.\d+)?\s?%)`)

// UngroundedPriceClaim reports whether the reply states a price/percent while
// no KB lookup happened this turn. The deterministic backstop behind the
// system prompt's "you do not know pricing" rule.
func UngroundedPriceClaim(reply string, kbUsedThisTurn bool) bool {
	if kbUsedThisTurn {
		return false
	}
	return priceClaimPattern.MatchString(reply)
}
