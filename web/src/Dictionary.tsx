import { useState, type ReactNode } from "react";
import type { SettingsProps } from "./api";
import { Title, Block, Button, Confirm, ErrorText, Search } from "./ui";

export default function Dictionary({
  settings: { Terms },
  change,
  sync,
}: SettingsProps & { sync: ReactNode }) {
  const [input, setInput] = useState(""),
    [filter, setFilter] = useState(""),
    [remove, setRemove] = useState("");
  const word = input.trim();
  const issue = Terms.some((t) => t.Word === word)
    ? "这个词条已存在"
    : [...word].length > 100
      ? "词条不能超过 100 个字符"
      : "";
  function add() {
    if (!word || issue) return;
    change({ Terms: [{ Word: word, Enabled: true }, ...Terms] });
    setInput("");
    setFilter("");
  }
  const rows = Terms.filter((t) =>
    t.Word.toLowerCase().includes(filter.trim().toLowerCase()),
  );
  return (
    <>
      <Title action={sync}>个人词典</Title>
      <Block title="新词条">
        <form
          className="inline add"
          onSubmit={(e) => {
            e.preventDefault();
            add();
          }}
        >
          <input
            aria-label="新词条"
            placeholder="人名、产品名或缩写"
            value={input}
            onChange={(e) => setInput(e.target.value)}
          />
          <Button type="submit" kind="fill" disabled={!word || !!issue}>
            添加词条
          </Button>
        </form>
        <ErrorText message={issue} />
        <small>
          已用 {Terms.length} / 200　超过上限后会自动精简，包括手动添加的词条。
        </small>
      </Block>
      <Block
        title="词条"
        action={<Search label="搜索词条" value={filter} change={setFilter} />}
      >
        {!rows.length ? (
          <p className="empty">{filter ? "没有匹配的词条" : "还没有词条"}</p>
        ) : (
          <table>
            <thead>
              <tr>
                <th>词条</th>
                <th>来源</th>
                <th>状态</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((t) => (
                <tr key={t.Word}>
                  <td>{t.Word}</td>
                  <td>{t.Origin === "agent" ? "自动学习" : "手动添加"}</td>
                  <td>
                    <Button
                      kind="small"
                      role="switch"
                      aria-label={"启用 " + t.Word}
                      aria-checked={t.Enabled}
                      onClick={() =>
                        change({
                          Terms: Terms.map((x) =>
                            x === t ? { ...x, Enabled: !x.Enabled } : x,
                          ),
                        })
                      }
                    >
                      {t.Enabled ? "已启用" : "已停用"}
                    </Button>
                  </td>
                  <td>
                    <Button
                      kind="small"
                      aria-label={"删除 " + t.Word}
                      onClick={() => setRemove(t.Word)}
                    >
                      删除
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </Block>
      {remove && (
        <Confirm
          title="删除词条？"
          body={"将从所有设备移除“" + remove + "”。"}
          accept="删除"
          onClose={() => setRemove("")}
          onConfirm={() =>
            change({ Terms: Terms.filter((t) => t.Word !== remove) })
          }
        />
      )}
    </>
  );
}
