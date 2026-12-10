import { expect, test } from "bun:test";
import { orderChannelOptions } from "./channel-options";

test("offers enabled channel types once and preserves the existing channel", () => {
  const accounts = [
    { channel: "wechat", enabled: true },
    { channel: "wechat", enabled: true },
    { channel: "paypal", enabled: false },
  ] as const;

  expect(orderChannelOptions(accounts, "alipay")).toEqual(["alipay", "wechat"]);
  expect(orderChannelOptions(accounts, "wechat")).toEqual(["wechat"]);
  expect(orderChannelOptions([], "")).toEqual([]);
});
