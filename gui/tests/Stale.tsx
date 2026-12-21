import { launch } from "../src/shell";
import { fixture } from "./mock";

const port = fixture();
let first = 0;
let reads = 0;
launch({
  ...port,
  async nextStatus(subscription) {
    const snapshot = await port.nextStatus(subscription);
    if (!snapshot) return null;
    if (!first) {
      first = subscription;
      return snapshot;
    }
    reads++;
    if (subscription !== first) return reads === 6 ? { ...snapshot, tun: false } : null;
    if (reads <= 3) return { ...snapshot, sampledAt: Date.now() - 16_000, tun: false };
    if (reads === 4) return { ...snapshot, count: 42 };
    throw new Error("Status stream interrupted");
  },
});
