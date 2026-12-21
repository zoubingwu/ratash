import { launch } from "../src/shell";
import { fixture } from "./mock";

const port = fixture();
let first = true;
let recovered = false;
launch({
  ...port,
  watch(details) {
    if (details) recovered = true;
    return port.watch(details);
  },
  async nextStatus(subscription) {
    const snapshot = await port.nextStatus(subscription);
    if (!first && !recovered) snapshot.sampledAt -= 10_000;
    first = false;
    return snapshot;
  },
});
