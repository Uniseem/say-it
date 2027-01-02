import { useEffect, useState } from "react";
import { api, errorMessage } from "./api";
import type { Method } from "./Setup";
import { Loading, ErrorText, Field, Button } from "./ui";

export default function Login() {
  const [ready, setReady] = useState(false);
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  function load() {
    setError("");
    api<{ setup: boolean }>("status")
      .then((r) => {
        if (r.setup)
          setError("请先在服务器终端或 Compose 文件中配置服务密码。");
        else setReady(true);
      })
      .catch(() => setError("无法连接服务，请稍后重试"));
  }
  useEffect(load, []);
  async function login() {
    if (busy || !ready || !password) return;
    setBusy(true);
    try {
      const result = await api<{ token: string; onboarding?: Method }>(
        "login",
        { Password: password },
      );
      sessionStorage.setItem("token", result.token);
      if (result.onboarding)
        sessionStorage.setItem("onboarding", result.onboarding);
      else sessionStorage.removeItem("onboarding");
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
        {!ready ? (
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
            <h1>登录管理后台</h1>
            <p className="subtle">{location.host}</p>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void login();
              }}
            >
              <Field
                label="服务密码"
                type="password"
                autoComplete="current-password"
                value={password}
                placeholder="输入服务密码"
                onChange={(v) => {
                  setPassword(v);
                  setError("");
                }}
              />
              <ErrorText message={error} />
              <Button type="submit" kind="fill" disabled={busy || !password}>
                {busy ? "正在登录…" : "登录"}
              </Button>
            </form>
            <small>
              请使用部署时设置的服务密码。桌面端和管理后台共用此密码。
            </small>
          </>
        )}
      </section>
    </main>
  );
}
