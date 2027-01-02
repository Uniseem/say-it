export type Style = { Name: string; Instruction: string };
export type Term = {
  Word: string;
  Enabled: boolean;
  Origin?: string;
  Count?: number;
};
export type Settings = {
  Language: string;
  Preferences: string;
  Retention: number;
  Styles: Record<string, Style>;
  Terms: Term[];
  Rev: number;
  Updated: number;
  Device: string;
};
export type Model = {
  ASRKey: string;
  LLMKey: string;
  Region: string;
  Workspace: string;
  Base: string;
  Model: string;
  HasLLM: boolean;
  HasASR: boolean;
  Agent: string;
};
export type Entry = {
  ID: string;
  Mode: string;
  Selection: string;
  Style: string;
  Format: string;
  Raw: string;
  Text: string;
  Outcome: string;
  Created: number;
  Duration: number;
};
export async function api<T = unknown>(op: string, data?: unknown): Promise<T> {
  const token = sessionStorage.getItem("token");
  const res = await fetch("./api/" + op, {
    method: data === undefined ? "GET" : "POST",
    headers: {
      "Content-Type": "application/json",
      ...(token ? { Authorization: "Bearer " + token } : {}),
    },
    body: JSON.stringify(data),
  });
  if (res.status === 401 && op !== "login") {
    sessionStorage.removeItem("token");
    location.reload();
  }
  const body = await res.json();
  if (!res.ok) throw Error(body.error || "请求失败");
  return body;
}
export const stamp = (ms: number) =>
  new Date(ms).toLocaleString("zh-CN", { hour12: false });
export const choices = (values: string[]) =>
  values.map((value) => ({ value, label: value }));
export const presets = ["自然", "正式", "简洁", "结构化"];

export function leave() {
  sessionStorage.removeItem("token");
  location.reload();
}
export function errorMessage(e: unknown) {
  return e instanceof Error &&
    !(e instanceof TypeError || e instanceof SyntaxError)
    ? e.message
    : "无法连接服务，请检查网络后重试";
}
export function validPassword(value: string) {
  const size = new TextEncoder().encode(value).length;
  return size >= 8 && size <= 72;
}
export type SettingsProps = {
  settings: Settings;
  change: (patch: Partial<Settings>) => void;
};
