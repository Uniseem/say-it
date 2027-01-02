import { useState, type ReactNode } from "react";
import {
  api,
  validPassword,
  leave,
  errorMessage,
  type SettingsProps,
} from "./api";
import {
  Title,
  Block,
  Button,
  Confirm,
  ErrorText,
  Field,
  Select,
  useNotice,
} from "./ui";

export default function Security({
  settings,
  change,
  sync,
  dirty,
  refresh,
}: SettingsProps & { dirty: boolean; sync: ReactNode; refresh: () => void }) {
  const [current, setCurrent] = useState(""),
    [password, setPassword] = useState(""),
    [repeat, setRepeat] = useState("");
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const [action, setAction] = useState<"clear" | "revoke" | number>();
  const notice = useNotice();
  async function update() {
    if (busy || dirty) return;
    if (!validPassword(password))
      return setError("新密码长度应为 8 至 72 字节");
    if (password !== repeat) return setError("两次输入的新密码不一致");
    setError("");
    setBusy(true);
    try {
      await api("password", { Current: current, Password: password });
      leave();
    } catch (e) {
      setError(errorMessage(e));
      setBusy(false);
    }
  }
  const close = () => setAction(undefined);
  const days = Array.from(
    new Set([1, 3, 7, 14, 30, 90, 365, settings.Retention]),
  ).sort((a, b) => a - b);
  return (
    <>
      <Title action={sync}>安全与存储</Title>
      <Block title="记录保留时间">
        <p>选区、识别文本和成稿到期后自动删除。原始音频不保存。</p>
        <div className="row">
          <div className="duration">
            <Select
              label="保留天数"
              value={String(settings.Retention)}
              options={days.map((n) => ({
                label: n + " 天",
                value: String(n),
              }))}
              onChange={(v) =>
                +v < settings.Retention
                  ? setAction(+v)
                  : change({ Retention: +v })
              }
            />
          </div>
          <Button onClick={() => setAction("clear")}>清空转录记录</Button>
        </div>
      </Block>
      <Block title="登录密码">
        <form
          className="fields"
          onSubmit={(e) => {
            e.preventDefault();
            void update();
          }}
        >
          <div className="full">
            <Field
              label="当前密码"
              type="password"
              autoComplete="current-password"
              placeholder="请输入当前密码"
              value={current}
              onChange={setCurrent}
            />
          </div>
          <Field
            label="新密码"
            type="password"
            placeholder="8 至 72 字节"
            autoComplete="new-password"
            value={password}
            onChange={setPassword}
          />
          <Field
            label="确认新密码"
            type="password"
            autoComplete="new-password"
            placeholder="再次输入新密码"
            value={repeat}
            onChange={setRepeat}
          />
          <footer className="full">
            <ErrorText message={error} />
            <Button
              type="submit"
              kind="fill"
              disabled={dirty || busy || !current || !password || !repeat}
            >
              修改密码并重新登录
            </Button>
          </footer>
        </form>
      </Block>
      <section className="block">
        <div className="row">
          <div>
            <h2>设备登录</h2>
            <p className="subtle">保留当前会话，其他设备需要重新输入密码。</p>
          </div>
          <Button onClick={() => setAction("revoke")}>撤销其他设备登录</Button>
        </div>
      </section>
      {typeof action === "number" && (
        <Confirm
          title={"只保留最近 " + action + " 天的记录？"}
          body="超过新期限的记录会立即删除，无法恢复。"
          accept="缩短保留时间"
          onClose={close}
          onConfirm={() => change({ Retention: action })}
        />
      )}
      {action === "clear" && (
        <Confirm
          title="清空转录记录？"
          body="所有转录记录都将永久删除。个人词典和写作偏好会保留。"
          accept="清空记录"
          onClose={close}
          onConfirm={async () => {
            await api("delete", { All: true });
            refresh();
            notice("已清空转录记录");
          }}
        />
      )}
      {action === "revoke" && (
        <Confirm
          title="撤销其他设备登录？"
          body="除当前会话外，所有设备都需要重新输入密码。"
          accept="撤销登录"
          onClose={close}
          onConfirm={async () => {
            await api("revoke", {});
            notice("已撤销其他设备登录");
          }}
        />
      )}
    </>
  );
}
