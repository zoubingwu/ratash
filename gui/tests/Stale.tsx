import { launch } from "../src/shell";
import { fixture } from "./mock";

const port = fixture();
let fresh = true;
launch({
  ...port,
  async nextStatus(subscription) {
    const snapshot = await port.nextStatus(subscription);
    if (!fresh) snapshot.sampledAt -= 10_000;
    fresh = false;
    return snapshot;
  },
});
