import { useEffect, useState } from "react";
import { api, validPassword, errorMessage } from "./api";
import { Loading, ErrorText, Field, Button } from "./ui";

export default function Login() {
  const [setup, setSetup] = useState<boolean>();
  const [password, setPassword] = useState("");
  const [repeat, setRepeat] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  function load() {
    setError("");
    api<{ setup: boolean }>("status")
      .then((r) => setSetup(r.setup))
      .catch(() => setError("无法连接服务，请稍后重试"));
  }
  useEffect(load, []);
  async function login() {
    if (busy || setup === undefined || !password) return;
    if (setup && !validPassword(password))
      return setError("密码长度应为 8 至 72 字节");
    if (setup && password !== repeat) return setError("两次输入的密码不一致");
    setBusy(true);
    try {
      const result = await api<{ token: string }>("login", {
        Setup: setup,
        Password: password,
      });
      sessionStorage.setItem("token", result.token);
      location.reload();
    } catch (e) {
      setError(errorMessage(e));
      setBusy(false);
    }
  }
  return (
    <main className="auth">
      <section className="block">
        <div className="inline">
          <img src="./say-it.png" alt="" width="24" height="24" />
          <strong>Say It</strong>
        </div>
        {setup === undefined ? (
          error ? (
            <>
              <ErrorText message={error} />
              <Button onClick={load}>重新连接</Button>
            </>
          ) : (
            <Loading />
          )
        ) : (
          <>
            <h1>{setup ? "设置服务密码" : "登录管理后台"}</h1>
            <p className="subtle">
              {setup ? "桌面端和管理后台共用同一密码。" : location.host}
            </p>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void login();
              }}
            >
              <Field
                label="服务密码"
                type="password"
                autoComplete={setup ? "new-password" : "current-password"}
                value={password}
                placeholder={setup ? "8 至 72 字节" : "输入服务密码"}
                onChange={(v) => {
                  setPassword(v);
                  setError("");
                }}
              />
              {setup && (
                <Field
                  label="确认密码"
                  type="password"
                  autoComplete="new-password"
                  value={repeat}
                  placeholder="再次输入密码"
                  onChange={(v) => {
                    setRepeat(v);
                    setError("");
                  }}
                />
              )}
              <ErrorText message={error} />
              <Button
                type="submit"
                kind="fill"
                disabled={busy || !password || (setup && !repeat)}
              >
                {busy ? "正在登录…" : setup ? "设置密码并进入" : "登录"}
              </Button>
            </form>
            <small>
              {setup ? location.host : "桌面端和管理后台共用同一密码。"}
            </small>
          </>
        )}
      </section>
    </main>
  );
}
