import { price } from "./domain";

export async function quoteRoute(request: Request): Promise<Response> {
  const { units } = await request.json();
  return Response.json({ cents: price(units) });
}

export const routes = { "POST /quotes": quoteRoute };
