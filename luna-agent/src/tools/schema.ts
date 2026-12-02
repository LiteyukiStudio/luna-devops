import { z } from "zod"

export function zodInputJsonSchema(schema: z.ZodType): Record<string, unknown> {
  const value = z.toJSONSchema(schema, { io: "input" }) as Record<string, unknown>
  delete value.$schema
  return value
}
