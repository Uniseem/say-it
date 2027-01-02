import { useState } from "react";
import { api, errorMessage, type Model } from "./api";
import {
  Field,
  Select,
  Button,
  Block,
  Title,
  ErrorText,
  useNotice,
} from "./ui";

export type Checks = { Realtime: boolean; File: boolean; LLM: boolean };
export default function Models({
  saved,
  onSave,
  checks,
  setChecks,
}: {
  saved: Model;
  onSave: (v: Model) => void;
  checks?: Checks;
  setChecks: (v?: Checks) => void;
}) {
  const [draft, setDraft] = useState<Model>();
  const [busy, setBusy] = useState(""),
    [error, setError] = useState("");
  const notice = useNotice();
  const c = draft ?? saved;
  const newBase = c.Base !== saved.Base;
  function update(p: Partial<Model>) {
    setDraft({ ...c, ...p });
    setError("");
    setChecks();
  }
  function field(
    key: "Model" | "LLMKey" | "Base" | "ASRKey" | "Workspace",
    label: string,
    placeholder: string,
  ) {
    const secret = key.endsWith("Key"),
      exists = key === "ASRKey" ? saved.HasASR : !newBase && saved.HasLLM;
    return (
      <Field
        label={label}
        type={secret ? "password" : "text"}
        autoComplete={secret ? "new-password" : "off"}
        placeholder={secret && exists ? "已保存，留空沿用" : placeholder}
        value={c[key]}
        spellCheck={false}
        disabled={!!busy}
        onChange={(v) => update({ [key]: v })}
      />
    );
  }
  const blocked =
    !!busy ||
    (!c.ASRKey.trim() && !c.HasASR) ||
    !c.Base.trim() ||
    !c.Model.trim();
  async function submit(op: "models" | "check") {
    if (blocked) return;
    setBusy(op);
    setError("");
    try {
      if (op === "check") {
        setChecks();
        setChecks(await api<Checks>("check", c));
      } else {
        await api("models", c);
        onSave({
          ...c,
          HasASR: true,
          HasLLM: !!c.LLMKey || (!newBase && saved.HasLLM),
          ASRKey: "",
          LLMKey: "",
        });
        setDraft(undefined);
        notice("模型配置已保存");
      }
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy("");
    }
  }
  return (
    <>
      <Title action={draft && <small>未保存</small>}>模型连接</Title>
      <Block title="语音识别">
        <p className="subtle">阿里云百炼</p>
        <div className="fields">
          <Field label="识别模型" readOnly value="Qwen-Audio-4-ASR" />
          <Select
            label="百炼地域"
            value={c.Region}
            disabled={!!busy}
            options={[
              { value: "cn-beijing", label: "中国内地（北京）" },
              { value: "ap-southeast-1", label: "国际（新加坡）" },
            ]}
            onChange={(Region) => update({ Region })}
          />
          {field("ASRKey", "百炼 API Key", "输入百炼密钥")}
          {field("Workspace", "工作空间 ID（选填）", "默认工作空间")}
        </div>
      </Block>
      <Block title="文字整理">
        <p className="subtle">兼容 OpenAI Chat Completions 的接口</p>
        <div className="fields">
          <div className="full">
            {field("Base", "接口地址", "服务的基础地址")}
          </div>
          {field("Model", "模型名称", "输入模型名称")}
          {field("LLMKey", "LLM API Key", "输入文字模型密钥")}
        </div>
        {newBase && saved.HasLLM && !c.LLMKey && (
          <p role="alert">
            接口地址已更改，原密钥不会用于新地址。需要密钥时请重新填写。
          </p>
        )}
      </Block>
      <ErrorText message={error} />
      <div className="row">
        <p className="subtle">测试连接会调用模型，可能产生费用。</p>
        <div className="inline">
          {draft && (
            <Button
              kind="bare"
              disabled={!!busy}
              onClick={() => {
                setDraft(undefined);
                setError("");
                setChecks();
              }}
            >
              取消
            </Button>
          )}
          <Button disabled={blocked} onClick={() => submit("check")}>
            {busy === "check" ? "测试中…" : "测试连接"}
          </Button>
          <Button
            kind="fill"
            disabled={blocked || !draft}
            onClick={() => submit("models")}
          >
            {busy === "models" ? "保存中…" : "保存模型"}
          </Button>
        </div>
      </div>
      {checks && (
        <Block title="测试结果">
          <div role="status" className="row">
            {(["Realtime", "File", "LLM"] as const).map((k, i) => (
              <span key={k} className={checks[k] ? "" : "error"}>
                {["实时识别", "文件识别", "文字整理"][i]}
                {checks[k] ? "正常" : "失败"}
              </span>
            ))}
          </div>
        </Block>
      )}
    </>
  );
}
