import { expect, test } from "bun:test";
import { createInstance } from "i18next";
import en from "../../../i18n/locales/en.json";
import zhCN from "../../../i18n/locales/zh-CN.json";
import { createSidebarData } from "./sidebar-data";

test.each([
  ["en", en, "Compensation", "Compensation overview", "Payment discrepancies"],
  ["zh-CN", zhCN, "支付补偿", "补偿概览", "支付差异"],
] as const)("groups compensation pages in the %s sidebar", async (lng, translation, title, overview, discrepancies) => {
  const i18n = createInstance();
  await i18n.init({ lng, resources: { [lng]: { translation } } });
  const item = createSidebarData(i18n.t).navGroups
    .flatMap((group) => group.items)
    .find((entry) => entry.title === title);

  expect(item?.items).toEqual([
    { title: overview, url: "/reconciliations" },
    { title: discrepancies, url: "/reconciliations/discrepancies" },
  ]);
});
