import { useState } from "react";
import {
  api,
  choices,
  stamp,
  presets,
  customLabel,
  styleLabel,
  errorMessage,
  type Entry,
  type Settings,
} from "./api";
import {
  Title,
  Button,
  Block,
  Confirm,
  Select,
  Search,
  Loading,
  useNotice,
} from "./ui";

function download(entries: Entry[]) {
  const link = document.createElement("a");
  link.download = "say-it.json";
  link.href = URL.createObjectURL(
    new Blob([JSON.stringify(entries, null, 2)], { type: "application/json" }),
  );
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}
export default function History({
  settings,
  rows,
  loading,
  refresh,
  selected,
  select,
}: {
  settings: Settings;
  rows: Entry[];
  loading: boolean;
  refresh: () => void;
  selected: string;
  select: (id: string) => void;
}) {
  const [filter, setFilter] = useState(""),
    [remove, setRemove] = useState("");
  const [style, setStyle] = useState(presets[0]),
    [format, setFormat] = useState("纯文本");
  const [redo, setRedo] = useState<Record<string, string>>({}),
    [working, setWorking] = useState("");
  const notice = useNotice();
  const options = [
    ...choices(presets),
    ...Object.entries(settings.Styles).map(([value, x]) => ({
      value: value === "文言文" ? "custom:文言文" : value,
      label: customLabel(x.Name),
    })),
  ];
  const current = options.some((o) => o.value === style) ? style : presets[0];
  async function rewrite(ID: string) {
    setWorking(ID);
    try {
      const result = await api<{ Text: string }>("redo", {
        ID,
        Style: current,
        Format: format,
      });
      setRedo((prev) => ({ ...prev, [ID]: result.Text }));
    } catch (e) {
      notice(errorMessage(e));
    } finally {
      setWorking("");
    }
  }
  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      notice("已复制");
    } catch {
      notice("浏览器无法访问剪贴板，请选中文字手动复制。");
    }
  }
  const x = rows.find((r) => r.ID === selected);
  if (x)
    return (
      <>
        <Title action={<Button onClick={() => select("")}>返回记录</Button>}>
          转录记录
        </Title>
        <Block
          title="成稿"
          action={<Button onClick={() => copy(x.Text)}>复制原稿</Button>}
        >
          <p className="copy">{x.Text}</p>
          {x.Selection && (
            <>
              <h2>原选区</h2>
              <p className="copy">{x.Selection}</p>
            </>
          )}
          <h2>原始识别</h2>
          <p className="copy">{x.Raw}</p>
        </Block>
        <Block title="重新整理">
          <div className="fields">
            <Select
              label="写作风格"
              options={options}
              value={current}
              onChange={setStyle}
              disabled={!!working}
            />
            <Select
              label="输出格式"
              options={choices(["纯文本", "Markdown"])}
              value={format}
              onChange={setFormat}
              disabled={!!working}
            />
          </div>
          {redo[x.ID] ? (
            <>
              <div className="row">
                <h2>新成稿</h2>
                <Button onClick={() => copy(redo[x.ID])}>复制新成稿</Button>
              </div>
              <p className="copy">{redo[x.ID]}</p>
            </>
          ) : (
            <small>重新整理会调用文字模型，原稿会保留。</small>
          )}
        </Block>
        <div className="row">
          <Button disabled={working === x.ID} onClick={() => setRemove(x.ID)}>
            删除记录
          </Button>
          <Button
            kind="fill"
            disabled={!!working}
            onClick={() => rewrite(x.ID)}
          >
            {working === x.ID ? "整理中…" : "重新整理"}
          </Button>
        </div>
        {remove && (
          <Confirm
            title="删除这条记录？"
            body="选区、原始识别和成稿将一起删除，无法恢复。"
            accept="删除"
            onClose={() => setRemove("")}
            onConfirm={async () => {
              await api("delete", { IDs: [remove] });
              select("");
              refresh();
              notice("记录已删除");
            }}
          />
        )}
      </>
    );
  const entries = rows.filter((r) =>
    [r.Text, r.Raw, r.Selection]
      .join(" ")
      .toLowerCase()
      .includes(filter.trim().toLowerCase()),
  );
  const groups = new Map<string, Entry[]>();
  const today = new Date().toLocaleDateString("zh-CN");
  for (const row of entries) {
    const key = new Date(row.Created).toLocaleDateString("zh-CN");
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key)!.push(row);
  }
  return (
    <>
      <Title
        action={
          <div className="inline">
            <Button kind="bare" disabled={loading} onClick={refresh}>
              刷新
            </Button>
            <Button
              kind="fill"
              disabled={loading || !entries.length}
              onClick={() => download(entries)}
            >
              导出筛选结果
            </Button>
          </div>
        }
      >
        转录记录
      </Title>
      <Search label="搜索记录" value={filter} change={setFilter} />
      {loading && !entries.length ? (
        <Loading />
      ) : !entries.length ? (
        <p className="empty">{filter ? "没有匹配的记录" : "暂无转录记录"}</p>
      ) : (
        Array.from(groups, ([day, items]) => (
          <Block key={day} title={day === today ? "今天" : day}>
            <div>
              {items.map((r) => (
                <div className="row entry" key={r.ID}>
                  <div className="grow">
                    <p className="clip">{r.Text || r.Raw}</p>
                    <small className="metadata">
                      <span>{r.Mode === "edit" ? "修改" : "听写"}</span>
                      <span>{stamp(r.Created).split(" ").pop()}</span>
                      <span>{(r.Duration / 1000).toFixed(1)} 秒</span>
                      <span>{styleLabel(settings, r.Style)}</span>
                      <span>{r.Format}</span>
                    </small>
                  </div>
                  <div className="inline">
                    <Button kind="small" onClick={() => copy(r.Text)}>
                      复制原稿
                    </Button>
                    <Button kind="small" onClick={() => select(r.ID)}>
                      查看详情
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          </Block>
        ))
      )}
      <small>
        共 {entries.length} 条　保留 {settings.Retention} 天
      </small>
    </>
  );
}
