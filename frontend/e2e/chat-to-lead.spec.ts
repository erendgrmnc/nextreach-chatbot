import { Page, expect, test } from "@playwright/test";

// Every assistant reply below is scripted by the keyless mock adapter
// (internal/llm/mock.go). The exact turn sequence this test encodes:
//
//  1. "How much does the Growth plan cost?"
//     -> search_kb(pricing) -> update_lead{problem, intent: pricing}
//     -> KB pricing template ($99/$299/$799) + "Which company are you with?"
//  2. "Acme E2E Store"
//     -> update_lead{company} -> "Got it, thanks! Roughly how big is the team?"
//  3. "I want a demo, my email is <unique>"
//     -> update_lead{email} -> confirmation: "... or shall I submit it now?"
//  4. "yes, submit it"
//     -> update_lead (all slots already set) -> finalize_lead{confirmed: true}
//     -> done message + submitted view.
//
// If the finalize gate ever refuses for a missing company (it should not here,
// company is captured on turn 2), the mock asks "Almost there - Which company
// are you with?"; the test answers once and confirms again.

const REPLY_TIMEOUT_MS = 15_000;

const ADMIN_TOKEN = "dev-admin-token";

async function sendMessage(page: Page, text: string): Promise<void> {
  const composer = page.locator(".widget-composer textarea");
  await composer.fill(text);
  await composer.press("Enter");
}

test("pricing chat captures a lead and surfaces it in admin triage", async ({ page }) => {
  const uniqueEmail = `e2e+${Date.now()}@example.com`;

  await page.goto("/");
  await expect(page.locator("h1").first()).toBeVisible();
  await page.locator(".widget-launcher").click();

  const transcript = page.locator(".widget-messages");
  await expect(transcript.locator(".bubble-assistant").first()).toBeVisible();

  // Turn 1: grounded pricing answer, then the first slot question.
  await sendMessage(page, "How much does the Growth plan cost?");
  await expect(transcript).toContainText("$299", { timeout: REPLY_TIMEOUT_MS });
  await expect(transcript).toContainText(/company are you with/i, { timeout: REPLY_TIMEOUT_MS });

  // Turn 2: company slot; the mock acks and asks for team size next.
  await sendMessage(page, "Acme E2E Store");
  await expect(transcript).toContainText(/big is the team/i, { timeout: REPLY_TIMEOUT_MS });

  // Turn 3: the email turn always ends in the confirmation question.
  await sendMessage(page, `I want a demo, my email is ${uniqueEmail}`);
  await expect(transcript).toContainText(/submit|add anything/i, { timeout: REPLY_TIMEOUT_MS });

  // Turn 4: a clear yes finalizes. Company was captured on turn 2, so the
  // submitted view should appear directly - but tolerate one company nudge.
  await sendMessage(page, "yes, submit it");
  const submittedView = page.locator(".widget-done");
  const companyNudge = transcript.locator(".bubble-assistant").filter({ hasText: /almost there/i });
  await expect(submittedView.or(companyNudge.last()).first()).toBeVisible({
    timeout: REPLY_TIMEOUT_MS,
  });
  if (!(await submittedView.isVisible())) {
    await sendMessage(page, "Acme E2E Store");
    await expect(transcript).toContainText(/submit it now/i, { timeout: REPLY_TIMEOUT_MS });
    await sendMessage(page, "yes, submit it");
  }
  await expect(submittedView).toBeVisible({ timeout: REPLY_TIMEOUT_MS });

  // Admin triage: the finalized lead is on the roster under its unique email.
  await page.goto("/admin");
  await page.locator('input[name="token"]').fill(ADMIN_TOKEN);
  await page.locator('button[type="submit"]').click();

  await page.locator('input[type="search"]').fill(uniqueEmail);
  const leadRow = page.locator("tr").filter({ hasText: uniqueEmail });
  await expect(leadRow).toBeVisible({ timeout: REPLY_TIMEOUT_MS });

  await leadRow.click();
  const ticketModal = page.locator(".ticket-modal");
  await expect(ticketModal).toBeVisible();
  await expect(ticketModal.locator(".tier-badge").first()).toBeVisible();

  await ticketModal.locator("button.widget-close").click();
  await expect(ticketModal).toBeHidden();
});
