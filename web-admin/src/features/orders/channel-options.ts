import type { ChannelAccount } from "@/features/channels/types";

export function orderChannelOptions(
  accounts: readonly Pick<ChannelAccount, "channel" | "enabled">[],
  current: string,
): string[] {
  const options = new Set<string>();
  if (current) options.add(current);

  for (const account of accounts) {
    if (account.enabled) options.add(account.channel);
  }

  return [...options];
}
