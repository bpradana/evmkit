import { ponder } from "ponder:registry";
import { transfers } from "ponder:schema";

ponder.on("USDC:Transfer", async ({ event, context }) => {
  await context.db.insert(transfers).values({
    id: `${event.block.hash.toLowerCase()}:${event.log.logIndex}`,
    blockNumber: event.block.number,
    sender: event.args.from.toLowerCase(),
    recipient: event.args.to.toLowerCase(),
    amount: event.args.value.toString(),
  });
});
