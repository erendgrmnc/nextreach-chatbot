import { expect, test } from "@playwright/test";

// The composer caps messages at MAX_MESSAGE_CHARS (900, see frontend/src/api.ts)
// via the textarea's maxlength; a paste larger than the cap is truncated by the
// browser and the counter pins at the limit.

const MESSAGE_CHAR_LIMIT = 900;
const OVERSIZED_PASTE_LENGTH = 2000;

test("composer truncates an oversized paste to the message limit", async ({ page }) => {
  await page.goto("/");
  await page.locator(".widget-launcher").click();

  const composer = page.locator(".widget-composer textarea");
  await composer.click();
  await page.keyboard.insertText("x".repeat(OVERSIZED_PASTE_LENGTH));

  await expect(composer).toHaveValue("x".repeat(MESSAGE_CHAR_LIMIT));
  await expect(page.locator(".char-hint")).toHaveText(
    `${MESSAGE_CHAR_LIMIT}/${MESSAGE_CHAR_LIMIT}`,
  );
});
