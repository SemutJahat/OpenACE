import type { AgentModel } from "./api"

export const DEFAULT_MODEL = "__default__"
export const OTHER_MODEL = "__other__"

// Keeps a profile's saved model visible in the dropdown even when the CLI's list lacks it.
export function modelChoices(models: AgentModel[], current: string): AgentModel[] {
  if (current === "" || models.some((m) => m.id === current)) return models
  return [{ id: current, label: current }, ...models]
}
