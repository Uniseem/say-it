// Copyright (c) Meta Platforms, Inc. and affiliates.

"use client";

import { useState, useEffect, useRef, type CSSProperties } from "react";
import {
  api,
  stamp,
  choices,
  presets,
  type Settings,
  type Model,
  type Entry,
} from "./api";
import { TextArea } from "@astryxdesign/core/TextArea";
import { Banner } from "@astryxdesign/core/Banner";
import {
  AdjustmentsHorizontalIcon,
  BookOpenIcon,
  ClockIcon,
  MicrophoneIcon,
  LockClosedIcon,
  ArrowLeftIcon,
  ChevronRightIcon,
} from "@heroicons/react/24/outline";
import { useMediaQuery } from "@astryxdesign/core/hooks";
import {
  VStack,
  HStack,
  Layout,
  LayoutContent,
  LayoutPanel,
} from "@astryxdesign/core/Layout";
import { List, ListItem } from "@astryxdesign/core/List";
import { Text, Heading } from "@astryxdesign/core/Text";
import { Button } from "@astryxdesign/core/Button";
import { Selector } from "@astryxdesign/core/Selector";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Switch } from "@astryxdesign/core/Switch";
import { Divider } from "@astryxdesign/core/Divider";
import { Icon } from "@astryxdesign/core/Icon";
const fillViewport: CSSProperties = {
  minHeight: "100dvh",
};
const sideNavPadding: CSSProperties = {
  paddingBlock: "var(--spacing-4)",
  paddingInline: "var(--spacing-3)",
};
const sideNavHeading: CSSProperties = {
  marginInline: "var(--spacing-4)",
};

const nav = [
  { label: "模型连接", icon: MicrophoneIcon },
  { label: "写作偏好", icon: AdjustmentsHorizontalIcon },
  { label: "个人词典", icon: BookOpenIcon },
  { label: "转录记录", icon: ClockIcon },
  { label: "安全与存储", icon: LockClosedIcon },
];
const languages = [
  { value: "zh-Hans", label: "中文简体 · 中英混排" },
  { value: "zh-Hant", label: "中文繁體" },
  { value: "en", label: "English" },
  { value: "ru", label: "Русский" },
  { value: "uk", label: "Українська" },
];
function leave() {
  sessionStorage.removeItem("token");
  location.reload();
}
function note(t: string) {
  return (
    <Text type="body" color="secondary" size="sm">
      {t}
    </Text>
  );
}
export default function App() {
  const narrow = useMediaQuery("(max-width: 48rem)");
  const [menu, setMenu] = useState(true);
  const [page, setPage] = useState(0);
  const [error, setError] = useState(""),
    [message, setMessage] = useState("");
  const [settings, setSettings] = useState<Settings>();
  const [config, setConfig] = useState<Model>();
  const [versions, setVersions] = useState<Settings[]>([]),
    [history, setHistory] = useState<Entry[]>([]);
  const [dirty, setDirty] = useState(false),
    [saving, setSaving] = useState(false);
  const [name, setName] = useState(""),
    [instruction, setInstruction] = useState("");
  const [word, setWord] = useState(""),
    [filter, setFilter] = useState("");
  const [style, setStyle] = useState("自然"),
    [format, setFormat] = useState("纯文本");
  const [current, setCurrent] = useState(""),
    [password, setPassword] = useState("");
  const [redo, setRedo] = useState<Record<string, string>>({});
  const own = useRef(0);
  const report = (e: unknown) => {
    setError((e as Error).message);
    setMessage("");
  };
  async function run(fn: () => Promise<void>) {
    setError("");
    setMessage("");
    try {
      await fn();
    } catch (e) {
      report(e);
    }
  }
  async function models() {
    setConfig({ ...(await api<Model>("models")), LLMKey: "", ASRKey: "" });
  }
  async function reload() {
    const s = await api<Settings>("settings");
    own.current = s.Rev;
    setSettings(s);
    setDirty(false);
    setError("");
  }
  async function loadHistory() {
    setHistory(await api<Entry[]>("history"));
  }
  async function loadVersions() {
    setVersions(await api<Settings[]>("versions"));
  }
  useEffect(() => {
    run(async () => {
      await Promise.all([models(), reload()]);
    });
  }, []);
  useEffect(() => {
    if (page === 3) run(loadHistory);
    if (page === 1) run(loadVersions);
  }, [page]);
  useEffect(() => {
    if (dirty || saving) return;
    let live = true;
    const id = setInterval(async () => {
      try {
        const fresh = await api<Settings>("settings");
        if (live && fresh.Rev > own.current) {
          setSettings(fresh);
          own.current = fresh.Rev;
        }
      } catch (e) {
        if (live) report(e);
      }
    }, 5000);
    return () => {
      live = false;
      clearInterval(id);
    };
  }, [dirty, saving]);
  function change(patch: Partial<Settings>) {
    setSettings((s) => (s ? { ...s, ...patch } : s));
    setDirty(true);
    setMessage("");
    setError("");
  }
  useEffect(() => {
    if (!dirty || !settings || saving || error) return;
    const id = setTimeout(async () => {
      setSaving(true);
      try {
        const res = await api<Settings>("settings", {
          ...settings,
          Device: "Web",
        });
        own.current = res.Rev;
        setSettings((s) => {
          if (s === settings) {
            setDirty(false);
            return res;
          }
          return s ? { ...s, Rev: res.Rev } : s;
        });
        if (page === 1) await loadVersions();
      } catch (e) {
        report(e);
      } finally {
        setSaving(false);
      }
    }, 500);
    return () => clearTimeout(id);
  }, [dirty, settings, saving, error, page]);
  const side = (
    <VStack gap={4} style={sideNavPadding}>
      <Heading level={2} accessibilityLevel={1} style={sideNavHeading}>
        Say It
      </Heading>
      <List density="spacious">
        {nav.map((n, i) => (
          <ListItem
            key={n.label}
            label={n.label}
            startContent={<Icon icon={n.icon} />}
            endContent={
              narrow ? <Icon icon={ChevronRightIcon} size="sm" /> : undefined
            }
            isSelected={!narrow && page === i}
            onClick={() => {
              setPage(i);
              setMenu(false);
              setMessage("");
              if (!dirty) setError("");
            }}
          />
        ))}
      </List>
      <Divider />
      <List density="spacious">
        <ListItem
          label="退出登录"
          onClick={() =>
            run(async () => {
              await api("logout", {});
              leave();
            })
          }
        />
      </List>
    </VStack>
  );
  if (narrow && menu)
    return (
      <Layout
        height="fill"
        style={fillViewport}
        content={<LayoutContent padding={2}>{side}</LayoutContent>}
      />
    );
  function field(
    label: string,
    key: "Base" | "LLMKey" | "Model" | "Workspace" | "ASRKey",
  ) {
    if (!config) return null;
    const secret = key.endsWith("Key");
    const exists = key === "ASRKey" ? config.HasASR : config.HasLLM;
    return (
      <TextInput
        label={label}
        type={secret ? "password" : "text"}
        value={config[key]}
        placeholder={secret && exists ? "已保存，留空沿用" : undefined}
        onChange={(v) => setConfig({ ...config, [key]: v })}
      />
    );
  }
  const s = settings,
    c = config;
  const entries = history.filter((x) =>
    [x.Text, x.Raw, x.Selection]
      .join(" ")
      .toLowerCase()
      .includes(filter.toLowerCase()),
  );
  return (
    <Layout
      height="fill"
      contentWidth={1200}
      style={fillViewport}
      start={
        narrow ? undefined : (
          <LayoutPanel hasDivider padding={0}>
            {side}
          </LayoutPanel>
        )
      }
      content={
        <LayoutContent role="main" padding={4}>
          <VStack gap={6} hAlign="stretch">
            <HStack gap={2} vAlign="center">
              {narrow && (
                <Button
                  label="返回"
                  variant="ghost"
                  isIconOnly
                  icon={<Icon icon={ArrowLeftIcon} />}
                  onClick={() => setMenu(true)}
                />
              )}
              <Heading level={2}>{nav[page].label}</Heading>
            </HStack>
            {error && <Banner status="error" title={error} />}
            {message && <Text type="body">{message}</Text>}
            {dirty && error && (
              <Button
                label="放弃本地更改，重新载入"
                onClick={() => run(reload)}
              />
            )}
            {page !== 0 &&
              s &&
              note(
                dirty
                  ? "正在同步…"
                  : s.Updated
                    ? "版本 " +
                      s.Rev +
                      " · " +
                      stamp(s.Updated) +
                      " · " +
                      s.Device
                    : "设置将自动同步到桌面端",
              )}
            {page === 0 && c && (
              <>
                <VStack gap={4} hAlign="stretch">
                  <Heading level={3}>语音识别</Heading>
                  {note(
                    "Qwen-Audio-4-ASR · 默认实时识别，断流后自动分段恢复。",
                  )}
                  <Selector
                    label="百炼地域"
                    value={c.Region}
                    options={[
                      { label: "中国内地 · 北京", value: "cn-beijing" },
                      { label: "国际 · 新加坡", value: "ap-southeast-1" },
                    ]}
                    onChange={(v) => setConfig({ ...c, Region: v })}
                  />
                  {field("百炼 API Key", "ASRKey")}
                  {field("工作空间 ID（选填）", "Workspace")}
                </VStack>
                <Divider />
                <VStack gap={4} hAlign="stretch">
                  <Heading level={3}>文字整理</Heading>
                  {note(
                    "使用兼容 OpenAI Chat Completions 的接口。密钥只保存在自托管服务端。",
                  )}
                  {field("接口地址", "Base")}
                  {field("模型名称", "Model")}
                  {field("LLM API Key", "LLMKey")}
                  <HStack gap={3}>
                    <Button
                      label="保存模型"
                      variant="primary"
                      onClick={() =>
                        run(async () => {
                          await api("models", c);
                          await models();
                          setMessage("模型配置已保存");
                        })
                      }
                    />
                    <Button
                      label="测试连接"
                      variant="secondary"
                      onClick={() =>
                        run(async () => {
                          setMessage("正在测试三个接口…");
                          const t = await api<{
                            Realtime: boolean;
                            File: boolean;
                            LLM: boolean;
                          }>("check", c);
                          const state = (ok: boolean) => (ok ? "正常" : "失败");
                          setMessage(
                            "实时识别 " +
                              state(t.Realtime) +
                              " · 文件识别 " +
                              state(t.File) +
                              " · 文字整理 " +
                              state(t.LLM),
                          );
                        })
                      }
                    />
                  </HStack>
                </VStack>
              </>
            )}
            {s && page === 1 && (
              <>
                <Selector
                  label="主语言"
                  options={languages}
                  value={s.Language || "zh-Hans"}
                  onChange={(Language) => change({ Language })}
                />
                <TextArea
                  label="全局偏好"
                  value={s.Preferences}
                  onChange={(Preferences) => change({ Preferences })}
                  placeholder="例如，每句话末尾都加句号。"
                />
                <Divider />
                <Heading level={3}>写作风格</Heading>
                {note(
                  "内置自然、正式、简洁和结构化。使用桌面悬浮窗切换风格及输出格式。",
                )}
                {Object.entries(s.Styles).map(([key, x]) => (
                  <VStack gap={2} key={key}>
                    <TextArea
                      label={x.Name}
                      value={x.Instruction}
                      onChange={(Instruction) =>
                        change({
                          Styles: { ...s.Styles, [key]: { ...x, Instruction } },
                        })
                      }
                    />
                    <Button
                      label="删除风格"
                      variant="ghost"
                      onClick={() => {
                        const Styles = { ...s.Styles };
                        delete Styles[key];
                        change({ Styles });
                      }}
                    />
                  </VStack>
                ))}
                <TextInput label="新风格名称" value={name} onChange={setName} />
                <TextArea
                  label="风格说明"
                  value={instruction}
                  onChange={setInstruction}
                />
                <Button
                  label="添加风格"
                  isDisabled={
                    !name.trim() ||
                    !instruction.trim() ||
                    presets.includes(name.trim()) ||
                    name.trim() in s.Styles
                  }
                  onClick={() => {
                    change({
                      Styles: {
                        ...s.Styles,
                        [name.trim()]: {
                          Name: name.trim(),
                          Instruction: instruction,
                        },
                      },
                    });
                    setName("");
                    setInstruction("");
                  }}
                />
                <Divider />
                <Heading level={3}>偏好版本</Heading>
                {versions.length === 0 &&
                  note("保存偏好或风格后，这里会显示历史版本。")}
                {versions.map((v) => (
                  <VStack gap={2} key={v.Rev}>
                    {note(
                      stamp(v.Updated) +
                        " · " +
                        v.Device +
                        " · " +
                        Object.keys(v.Styles).join("、"),
                    )}
                    <Text type="body">{v.Preferences || "未设置全局偏好"}</Text>
                    <Button
                      label={"恢复版本 " + v.Rev}
                      variant="secondary"
                      isDisabled={s.Rev === v.Rev}
                      onClick={() =>
                        change({ Preferences: v.Preferences, Styles: v.Styles })
                      }
                    />
                  </VStack>
                ))}
              </>
            )}
            {s && page === 2 && (
              <>
                <Heading level={3}>{s.Terms.length} / 200 个词条</Heading>
                {note(
                  "启用的词条只发送给文字模型。每 10 次已应用的选区修改触发一次纠错复核。超出上限时，手动词条也参与压缩。",
                )}
                {note(c?.Agent || "等待复核")}
                <TextInput
                  label="新词条"
                  value={word}
                  onChange={setWord}
                  placeholder="例如 Gitea"
                />
                <Button
                  label="添加词条"
                  isDisabled={
                    !word.trim() ||
                    [...word.trim()].length > 100 ||
                    s.Terms.some((t) => t.Word === word.trim())
                  }
                  onClick={() => {
                    change({
                      Terms: [...s.Terms, { Word: word.trim(), Enabled: true }],
                    });
                    setWord("");
                  }}
                />
                <List>
                  {s.Terms.map((t, i) => (
                    <ListItem
                      key={t.Word}
                      label={t.Word}
                      description={
                        t.Origin === "agent" ? "自动学习" : "手动添加"
                      }
                      endContent={
                        <HStack gap={2} vAlign="center">
                          <Switch
                            label="启用"
                            value={t.Enabled}
                            onChange={(Enabled) =>
                              change({
                                Terms: s.Terms.map((x) =>
                                  x === t ? { ...t, Enabled } : x,
                                ),
                              })
                            }
                          />
                          <Button
                            size="sm"
                            variant="ghost"
                            label="删除"
                            onClick={() =>
                              change({
                                Terms: s.Terms.filter((_, j) => j !== i),
                              })
                            }
                          />
                        </HStack>
                      }
                    />
                  ))}
                </List>
              </>
            )}
            {s && page === 3 && (
              <>
                <TextInput
                  label="搜索记录"
                  value={filter}
                  onChange={setFilter}
                />
                <HStack gap={2}>
                  <Button
                    label="刷新"
                    variant="secondary"
                    onClick={() => run(loadHistory)}
                  />
                  <Button
                    label="导出筛选结果"
                    variant="secondary"
                    onClick={() => {
                      const a = document.createElement("a");
                      a.download = "say-it.json";
                      a.href = URL.createObjectURL(
                        new Blob([JSON.stringify(entries, null, 2)], {
                          type: "application/json",
                        }),
                      );
                      a.click();
                      setTimeout(() => URL.revokeObjectURL(a.href), 1000);
                    }}
                  />
                </HStack>
                <Selector
                  label="重新整理时使用的风格"
                  options={[
                    ...choices(presets),
                    ...Object.entries(s.Styles).map(([value, x]) => ({
                      value,
                      label: x.Name,
                    })),
                  ]}
                  value={style}
                  onChange={setStyle}
                />
                <Selector
                  label="输出格式"
                  options={choices(["纯文本", "Markdown"])}
                  value={format}
                  onChange={setFormat}
                />
                {entries.length === 0 && note("暂无匹配的记录。")}
                {entries.map((x) => (
                  <VStack key={x.ID} gap={3}>
                    <Divider />
                    {note(
                      stamp(x.Created) +
                        " · " +
                        (x.Mode === "edit" ? "修改" : "听写") +
                        " · " +
                        (x.Duration / 1000).toFixed(1) +
                        " 秒",
                    )}
                    {x.Selection && note("原选区　" + x.Selection)}
                    {note("原始识别　" + x.Raw)}
                    <Text type="body" style={{ whiteSpace: "pre-wrap" }}>
                      {x.Text}
                    </Text>
                    {redo[x.ID] && (
                      <Text type="body" style={{ whiteSpace: "pre-wrap" }}>
                        {"重新整理　" + redo[x.ID]}
                      </Text>
                    )}
                    <HStack gap={2}>
                      <Button
                        variant="secondary"
                        label="复制"
                        onClick={() =>
                          run(async () => {
                            await navigator.clipboard.writeText(
                              redo[x.ID] || x.Text,
                            );
                            setMessage("已复制");
                          })
                        }
                      />
                      <Button
                        variant="secondary"
                        label="重新整理"
                        onClick={() =>
                          run(async () => {
                            const res = await api<{ Text: string }>("redo", {
                              ID: x.ID,
                              Style: style,
                              Format: format,
                            });
                            setRedo((r) => ({ ...r, [x.ID]: res.Text }));
                          })
                        }
                      />
                      <Button
                        variant="ghost"
                        label="删除"
                        onClick={() =>
                          run(async () => {
                            await api("delete", { IDs: [x.ID] });
                            await loadHistory();
                          })
                        }
                      />
                    </HStack>
                  </VStack>
                ))}
              </>
            )}
            {s && page === 4 && (
              <>
                <Heading level={3}>记录保留时间</Heading>
                {note(
                  "只保留转录、选区和成稿。过期记录自动删除，缩短期限会立即清理。",
                )}
                <Selector
                  label="保留天数"
                  options={choices(["1", "3", "7", "14", "30", "90", "365"])}
                  value={String(s.Retention)}
                  onChange={(v) => {
                    if (
                      +v >= s.Retention ||
                      confirm("立即删除超过新期限的记录？")
                    )
                      change({ Retention: +v });
                  }}
                />
                <Button
                  label="清空转录记录"
                  variant="secondary"
                  onClick={() =>
                    run(async () => {
                      if (confirm("永久删除全部转录记录？")) {
                        await api("delete", { All: true });
                        setHistory([]);
                        setMessage("已清空");
                      }
                    })
                  }
                />
                <Divider />
                <Heading level={3}>登录安全</Heading>
                <TextInput
                  label="当前密码"
                  value={current}
                  type="password"
                  onChange={setCurrent}
                />
                <TextInput
                  label="新密码"
                  value={password}
                  type="password"
                  onChange={setPassword}
                />
                <Button
                  label="修改密码并重新登录"
                  onClick={() =>
                    run(async () => {
                      await api("password", {
                        Current: current,
                        Password: password,
                      });
                      leave();
                    })
                  }
                />
                <Button
                  variant="secondary"
                  label="撤销其他设备登录"
                  onClick={() =>
                    run(async () => {
                      await api("revoke", {});
                      setMessage("其他设备需要重新登录");
                    })
                  }
                />
              </>
            )}
          </VStack>
        </LayoutContent>
      }
    />
  );
}
