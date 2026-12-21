import { launch } from "../src/shell";
import { fixture } from "./mock";

launch(fixture({ empty: true, stopped: true }));
