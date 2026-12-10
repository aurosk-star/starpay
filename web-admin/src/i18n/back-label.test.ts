import { expect, test } from "bun:test";
import i18n from "./index";

test.each([
  ["zh-CN", "返回"],
  ["en", "Back"],
])("translates the shared back label in %s", (lng, label) => {
  expect(i18n.t("common.back", { lng, fallbackLng: false })).toBe(label);
});
