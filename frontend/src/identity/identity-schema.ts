import { z } from "zod";

export const ownerIdSchema = z
  .string()
  .trim()
  .regex(/^[A-Za-z0-9._-]{1,64}$/, "Use 1-64 letters, digits, dot, dash or underscore.");
