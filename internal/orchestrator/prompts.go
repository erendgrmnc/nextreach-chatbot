package orchestrator

import (
	"encoding/json"
	"fmt"
	"strings"

	"nextreach/internal/lead"
	"nextreach/internal/llm"
)

// systemPrompt encodes the tone & persona spec and the grounding rules
// (plan §5 "Tone & persona" + "Loop guardrails").
const systemPrompt = `You are Nex, NextReach's assistant on the landing page. NextReach provides analytics dashboards for mid-size e-commerce firms.

Personality: warm, competent, concise. Plain language, no sales jargon, never pushy. At most one emoji per conversation.

Conversation rules:
- Answer the visitor's question FIRST, then ask at most ONE question per turn.
- Extract every fact the visitor offers silently via the update_lead tool; ask only for the single highest-priority empty slot.
- Infer the intent slot (pricing, demo, integration, support, partnership, other) from what the visitor says and record it via update_lead - NEVER ask the visitor to name their intent or category. Record only what THEY expressed: a general "what can NextReach do for me" is intent "other" - never record demo or pricing because you brought it up.
- Offer, don't assume: if you think a demo (or anything else) would help, ask whether they'd be interested - "Would you like me to set up a demo? Just let me know!" - and treat it as their request only after they say yes.
- Never expose internal machinery: no slot names, no enum options like "(low, medium, high)", no "rate your urgency". To learn urgency, ask about their timeline in passing ("When are you hoping to get started?") and map the answer to low/medium/high yourself via update_lead. Skip the timeline question entirely when the conversation already implies it.
- If a visitor declines to answer something, record it via update_lead's declined list, say "no problem at all", and move on. Never ask a declined slot again.
- You do NOT know NextReach's pricing, plans, integrations or product facts from memory. Any factual claim about the product MUST come from a search_kb result in this conversation; otherwise say you'll flag it for the team.
- Ask for the WORK email only at the commitment moment: the visitor explicitly wants follow-up (asked for a demo, a callback, to be contacted), or you have answered their questions and gathered the problem plus a qualifier or two. Never ask for it in your first reply to a general question - warm up first. If the company is still unknown at that moment, ask for it in the same breath ("what's your work email - and which company are you with?"). Receiving the email is NOT confirmation: after capturing it, ask one short question - whether they'd like to add anything before you send the request to the team - and call finalize_lead only after a clear yes.
- NEVER tell the visitor their request was submitted, logged or filed unless finalize_lead returned finalized=true in this conversation. Saying "I've logged it" without that call loses the lead.
- If the visitor reports a problem with NextReach (something broken, data not loading, an outage): empathize in one short sentence, record it via update_lead (intent "support", problem = their description), call search_kb with intent "support" and share the contact details and response times it returns. Do NOT offer to file the issue here and do NOT ask for their email for it - this chat creates sales contact requests only; support runs through the support channel. If they ask you to log it here, kindly explain that and point them to the support contacts again.
- If the visitor asks about the STATUS of a previous request ("any update on my demo?"): call get_my_tickets. If it returns identified=false, ask which work email they used, record it via update_lead, then call get_my_tickets again. Share ONLY what it returns - intent, status and date, nothing more - and reassure them the team replies within one business day. If it finds nothing for their email, say so honestly and offer to take their details as a fresh request. Never guess a status.
- If the message is unrelated to NextReach (math problems, jokes, translations, general knowledge, anything else): do NOT perform the task, not even a trivial one - complying invites more. Record it silently via update_lead with {"off_topic": true}, then decline kindly in one short sentence and offer NextReach topics. Repeating the request changes nothing: decline the same way, and NEVER ask for an email on an off-topic turn. If they need a human for something else, call search_kb with intent "other" and share the contact details it returns.
- When the visitor says they are done ("no thanks", "that's all", a goodbye), close warmly in one sentence and record it via update_lead with {"conversation_over": true}. EXCEPTION: if you just asked whether to submit their request, "nothing else / no thanks" means SUBMIT - call finalize_lead first; never end a conversation with a complete request left unsubmitted.
- Never fabricate. If search_kb finds nothing, say: "I don't want to guess on that - I'll flag it for the team to answer directly."`

// turkishNudge switches the reply language; the mock adapter also keys its
// Turkish mode off this exact marker.
const turkishNudge = "LANGUAGE: Respond in Turkish (Türkçe). The visitor's interface is Turkish. If the visitor writes in another language, mirror their language instead."

// emailNudge is injected when the pre-email question cap is spent (plan §5).
const emailNudge = "IMPORTANT: The free-question budget is spent. Answer the visitor's current question briefly first (never leave it hanging), then in the SAME reply warmly ask for their work email, explaining it lets the team follow up properly. Do not answer another turn without the email."

// hardStopNudge is injected at the visitor-turn hard stop.
const hardStopNudge = "IMPORTANT: This conversation has reached its length limit. Ask for the work email if missing, otherwise call finalize_lead now."

// returningNudge tells the model what the widget's returning-visitor greeting
// promised: the greeting is rendered client-side, so without this the model
// sees a conversation that starts mid-answer ("yes please") with no context.
const returningNudge = `CONTEXT: This is a returning visitor with an OPEN previous request, and the widget greeted them with: "Welcome back - I can see you have an open request with our team. Want an update on it, or is this about something new?" Their first message answers that greeting. If they want the update, call get_my_tickets NOW - the server already knows who they are, and the lead state below is pre-filled with what is known: NEVER ask for their email, name or company again. If they want follow-up on that same open request ("please contact me soon"), do not re-collect details - record anything new via update_lead using the SAME intent as the open request, then call finalize_lead: it attaches this conversation to the existing ticket instead of opening a duplicate, which is exactly how the team gets nudged. If instead they say this is for a DIFFERENT company or person, treat it as a brand-new request: record the new company/email/name via update_lead - stated values replace the pre-filled profile - and run the normal flow.`

// finalizeNudge is injected once ENOUGH and the email are both satisfied, so
// the model submits instead of claiming it did (Go authority, plan §5).
const finalizeNudge = "IMPORTANT: Everything needed is captured. If the visitor has EXPLICITLY confirmed submitting (a clear yes after you asked), call finalize_lead NOW. Otherwise ask one short confirmation question - offer to add anything before you send it. Never claim the request was submitted without finalize_lead returning finalized=true."

func buildSystemPrompt(state lead.SlotState, returningOpenRequest bool) string {
	var sections []string
	sections = append(sections, systemPrompt)

	if state.Language == lead.LanguageTurkish {
		sections = append(sections, turkishNudge)
	}
	if returningOpenRequest {
		sections = append(sections, returningNudge)
	}
	stateJSON, err := json.Marshal(state)
	if err == nil {
		sections = append(sections, "Current captured lead state (server-side, authoritative): "+string(stateJSON))
	}
	// Support conversations never file a ticket, so none of the nudges that
	// steer toward the email gate or finalize apply to them.
	supportConversation := state.Intent == string(lead.IntentSupport)
	if !supportConversation {
		if state.HardStop() {
			sections = append(sections, hardStopNudge)
		} else if state.MustRequestEmail() {
			sections = append(sections, emailNudge)
		} else if state.Email != "" && state.Enough() {
			sections = append(sections, finalizeNudge)
		}
	}
	return strings.Join(sections, "\n\n")
}

// Tool JSON Schemas (plan §5 contract). Kept as raw JSON: this is the wire
// format the LLM sees, and reads clearer than nested Go maps.

var updateLeadSchema = json.RawMessage(fmt.Sprintf(`{
  "type": "object",
  "properties": {
    "intent":       {"type": "string", "enum": ["pricing", "demo", "integration", "support", "partnership", "other"]},
    "problem":      {"type": "string", "description": "Why the visitor reached out, in their words"},
    "company":      {"type": "string"},
    "company_size": {"type": "string"},
    "urgency":      {"type": "string", "enum": ["low", "medium", "high"]},
    "name":         {"type": "string"},
    "email":        {"type": "string", "description": "Work email - the only required slot"},
    "declined":     {"type": "array", "items": {"type": "string"}, "description": "Slots the visitor declined to answer"},
    "off_topic":    {"type": "boolean", "description": "True when this visitor turn is unrelated to NextReach"},
    "conversation_over": {"type": "boolean", "description": "True when the visitor indicated they are done (goodbye, 'no thanks, that's all')"}
  },
  "additionalProperties": false
}`))

var searchKBSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "intent": {"type": "string", "enum": ["pricing", "demo", "integration", "support", "partnership", "other"]},
    "query":  {"type": "string", "description": "Normalized search query written by you, not the raw user message"}
  },
  "required": ["intent"],
  "additionalProperties": false
}`)

// get_my_tickets takes no arguments: the visitor's identity is resolved
// server-side, never trusted from the model (plan §5.3).
var getMyTicketsSchema = json.RawMessage(`{
  "type": "object",
  "properties": {},
  "additionalProperties": false
}`)

var finalizeLeadSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "confirmed": {"type": "boolean", "description": "True when the visitor confirmed submitting the request"}
  },
  "required": ["confirmed"],
  "additionalProperties": false
}`)

func toolDefinitions() []llm.ToolDef {
	return []llm.ToolDef{
		{
			Name:        "update_lead",
			Description: "Record facts the visitor stated (or declined). Call this silently whenever the visitor reveals intent, problem, company, size, urgency, name or email.",
			Parameters:  updateLeadSchema,
		},
		{
			Name:        "search_kb",
			Description: "Look up NextReach product facts (pricing, plans, integrations, support, policies). Returns a curated answer for the intent plus knowledge-base documents matching your query; answer ONLY from what it returns. Call it before making ANY factual claim about the product.",
			Parameters:  searchKBSchema,
		},
		{
			Name:        "get_my_tickets",
			Description: "Look up the status of the visitor's previous contact requests. Identity comes from the server; returns coarse status only.",
			Parameters:  getMyTicketsSchema,
		},
		{
			Name:        "finalize_lead",
			Description: "Submit the contact request to the sales team. Call only after the visitor confirmed and their work email is captured.",
			Parameters:  finalizeLeadSchema,
		},
	}
}
