import assert from "node:assert/strict";
import { test } from "node:test";
import { ErrorCode, LevelrailApiError, isErrorCode } from "../src/index.ts";

test("isErrorCode narrows on the API error code", () => {
  const err = new LevelrailApiError(403, { code: "step_up_required", error: "step up" });
  assert.equal(isErrorCode(err, ErrorCode.step_up_required), true);
  assert.equal(isErrorCode(err, ErrorCode.not_found), false);
  assert.equal(isErrorCode(new Error("x"), ErrorCode.not_found), false);
  assert.equal(isErrorCode(new LevelrailApiError(404, "gone"), ErrorCode.not_found), true);
});
