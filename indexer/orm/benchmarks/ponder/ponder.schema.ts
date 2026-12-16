import { onchainTable } from "ponder";

export const transfers = onchainTable("transfers", (t) => ({
  id: t.text().primaryKey(),
  blockNumber: t.bigint("block_number").notNull(),
  sender: t.text().notNull(),
  recipient: t.text().notNull(),
  amount: t.text().notNull(),
}));
