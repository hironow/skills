import { expect, test } from "bun:test";
import { routes } from "./adapter";

test("the public quote handler maps the request to a domain price", async () => {
  const request = new Request("https://example.invalid/quotes", {
    method: "POST",
    body: JSON.stringify({ units: 3 }),
  });
  const response = await routes["POST /quotes"](request);
  expect(response.status).toBe(200);
  expect(await response.json()).toEqual({ cents: 6 });
});
