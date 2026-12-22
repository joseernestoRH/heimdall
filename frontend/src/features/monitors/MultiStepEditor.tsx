"use client";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

export type StepDraft = {
  id: string;
  url: string;
  method: string;
  timeoutSeconds: number;
  secretHeader: string;
  expectStatus: number;
  jsonPath: string;
  jsonEquals: string;
  extractName: string;
  extractPath: string;
};

const emptyStep = (index: number, timeoutSeconds: number): StepDraft => ({
  id: `s${index + 1}`,
  url: "https://",
  method: "GET",
  timeoutSeconds,
  secretHeader: "",
  expectStatus: 200,
  jsonPath: "",
  jsonEquals: "",
  extractName: "",
  extractPath: "",
});

export function parseStepsJson(raw: string, timeoutSeconds: number): StepDraft[] {
  try {
    const parsed = JSON.parse(raw) as unknown;
    if (!Array.isArray(parsed) || parsed.length === 0) return [emptyStep(0, timeoutSeconds)];
    return parsed.slice(0, 5).map((item, index) => {
      const step = item && typeof item === "object" ? (item as Record<string, unknown>) : {};
      const assert = step.assert && typeof step.assert === "object" ? (step.assert as Record<string, unknown>) : {};
      const extract = Array.isArray(step.extract) && step.extract[0] && typeof step.extract[0] === "object"
        ? (step.extract[0] as Record<string, unknown>)
        : {};
      return {
        id: String(step.id ?? `s${index + 1}`),
        url: String(step.url ?? ""),
        method: String(step.method ?? "GET") || "GET",
        timeoutSeconds: Number(step.timeoutSeconds) > 0 ? Number(step.timeoutSeconds) : timeoutSeconds,
        secretHeader: String(step.secretHeader ?? ""),
        expectStatus: Number(assert.expectStatus) > 0 ? Number(assert.expectStatus) : 200,
        jsonPath: String(assert.jsonPath ?? ""),
        jsonEquals: String(assert.jsonEquals ?? ""),
        extractName: String(extract.name ?? ""),
        extractPath: String(extract.path ?? ""),
      };
    });
  } catch {
    return [emptyStep(0, timeoutSeconds)];
  }
}

export function serializeSteps(steps: StepDraft[]): string {
  return JSON.stringify(
    steps.map((step) => ({
      id: step.id.trim() || "s1",
      url: step.url.trim(),
      method: step.method.trim() || "GET",
      timeoutSeconds: step.timeoutSeconds,
      ...(step.secretHeader.trim() ? { secretHeader: step.secretHeader.trim() } : {}),
      assert: {
        expectStatus: step.expectStatus || 200,
        ...(step.jsonPath.trim()
          ? { jsonPath: step.jsonPath.trim(), jsonEquals: step.jsonEquals, jsonMustExist: true }
          : {}),
      },
      ...(step.extractName.trim() && step.extractPath.trim()
        ? { extract: [{ name: step.extractName.trim(), path: step.extractPath.trim() }] }
        : {}),
    })),
  );
}

export function MultiStepEditor({
  value,
  timeoutSeconds,
  disabled,
  error,
  onChange,
}: {
  value: string;
  timeoutSeconds: number;
  disabled: boolean;
  error?: string;
  onChange: (next: string) => void;
}) {
  const steps = parseStepsJson(value, timeoutSeconds);

  function update(index: number, patch: Partial<StepDraft>) {
    const next = steps.map((step, i) => (i === index ? { ...step, ...patch } : step));
    onChange(serializeSteps(next));
  }

  return (
    <div className="space-y-3" id="mf-stepsJson">
      <p className="text-xs text-muted-foreground">
        1–5 sequential steps. Destinations are static; do not interpolate {"{{variables}}"} into URLs. Secret headers use opaque secret IDs.
      </p>
      {steps.map((step, index) => (
        <fieldset key={`${step.id}-${index}`} className="grid gap-2 rounded-md border p-3">
          <legend className="px-1 text-xs font-medium">Step {index + 1}</legend>
          <div className="grid grid-cols-2 gap-2">
            <div>
              <Label htmlFor={`mf-step-${index}-id`}>ID</Label>
              <Input
                id={`mf-step-${index}-id`}
                className="font-mono"
                disabled={disabled}
                value={step.id}
                onChange={(e) => update(index, { id: e.target.value })}
              />
            </div>
            <div>
              <Label htmlFor={`mf-step-${index}-method`}>Method</Label>
              <Input
                id={`mf-step-${index}-method`}
                className="font-mono"
                disabled={disabled}
                value={step.method}
                onChange={(e) => update(index, { method: e.target.value })}
              />
            </div>
          </div>
          <div>
            <Label htmlFor={`mf-step-${index}-url`}>URL</Label>
            <Input
              id={`mf-step-${index}-url`}
              className="font-mono"
              disabled={disabled}
              value={step.url}
              onChange={(e) => update(index, { url: e.target.value })}
            />
          </div>
          <div className="grid grid-cols-2 gap-2">
            <div>
              <Label htmlFor={`mf-step-${index}-timeout`}>Timeout (s)</Label>
              <Input
                id={`mf-step-${index}-timeout`}
                type="number"
                min={1}
                max={60}
                className="font-mono"
                disabled={disabled}
                value={step.timeoutSeconds}
                onChange={(e) => update(index, { timeoutSeconds: Number(e.target.value) })}
              />
            </div>
            <div>
              <Label htmlFor={`mf-step-${index}-status`}>Expected status</Label>
              <Input
                id={`mf-step-${index}-status`}
                type="number"
                className="font-mono"
                disabled={disabled}
                value={step.expectStatus}
                onChange={(e) => update(index, { expectStatus: Number(e.target.value) })}
              />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-2">
            <div>
              <Label htmlFor={`mf-step-${index}-json`}>JSON path</Label>
              <Input
                id={`mf-step-${index}-json`}
                className="font-mono"
                disabled={disabled}
                value={step.jsonPath}
                onChange={(e) => update(index, { jsonPath: e.target.value })}
              />
            </div>
            <div>
              <Label htmlFor={`mf-step-${index}-eq`}>JSON equals</Label>
              <Input
                id={`mf-step-${index}-eq`}
                className="font-mono"
                disabled={disabled}
                value={step.jsonEquals}
                onChange={(e) => update(index, { jsonEquals: e.target.value })}
              />
            </div>
          </div>
          <div className="grid grid-cols-2 gap-2">
            <div>
              <Label htmlFor={`mf-step-${index}-extract-name`}>Extract name</Label>
              <Input
                id={`mf-step-${index}-extract-name`}
                className="font-mono"
                disabled={disabled}
                value={step.extractName}
                onChange={(e) => update(index, { extractName: e.target.value })}
              />
            </div>
            <div>
              <Label htmlFor={`mf-step-${index}-extract-path`}>Extract path</Label>
              <Input
                id={`mf-step-${index}-extract-path`}
                className="font-mono"
                disabled={disabled}
                value={step.extractPath}
                onChange={(e) => update(index, { extractPath: e.target.value })}
              />
            </div>
          </div>
          <div>
            <Label htmlFor={`mf-step-${index}-secret`}>Secret ID (Authorization header)</Label>
            <Input
              id={`mf-step-${index}-secret`}
              className="font-mono"
              disabled={disabled}
              value={step.secretHeader}
              onChange={(e) => update(index, { secretHeader: e.target.value })}
            />
          </div>
          {steps.length > 1 ? (
            <Button
              type="button"
              variant="outline"
              disabled={disabled}
              onClick={() => onChange(serializeSteps(steps.filter((_, i) => i !== index)))}
            >
              Remove step
            </Button>
          ) : null}
        </fieldset>
      ))}
      {steps.length < 5 ? (
        <Button
          type="button"
          variant="outline"
          disabled={disabled}
          onClick={() => onChange(serializeSteps([...steps, emptyStep(steps.length, timeoutSeconds)]))}
        >
          Add step
        </Button>
      ) : null}
      {error ? (
        <p id="mf-stepsJson-error" className="text-xs text-unhealthy-fg">
          {error}
        </p>
      ) : null}
    </div>
  );
}
