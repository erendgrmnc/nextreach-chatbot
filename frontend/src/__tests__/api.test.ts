import { describe, expect, it } from "vitest";
import { ApiError, MAX_EMAIL_CHARS, MAX_MESSAGE_CHARS } from "../api";

describe("ApiError", () => {
  it("carries the HTTP status alongside the message", () => {
    const unauthorized = new ApiError(401, "token rejected");
    expect(unauthorized.status).toBe(401);
    expect(unauthorized.message).toBe("token rejected");
  });

  it("is a proper Error subclass so throw/catch chains keep working", () => {
    expect(new ApiError(500, "boom")).toBeInstanceOf(Error);
  });
});

describe("input limits mirrored from the server", () => {
  it("caps chat messages at 900 characters", () => {
    expect(MAX_MESSAGE_CHARS).toBe(900);
  });

  it("caps email addresses at the RFC 5321 length of 254 characters", () => {
    expect(MAX_EMAIL_CHARS).toBe(254);
  });
});
