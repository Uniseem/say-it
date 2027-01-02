import { Progress, type Method } from "./Setup";
import { useEffect, useState } from "react";
import { api, validPassword, errorMessage } from "./api";
import { Loading, ErrorText, Field, Button } from "./ui";

export default function Login() {
  const [setup, setSetup] = useState<boolean>();
  const [method, setMethod] = useState<Method>("cli");
  const [password, setPassword] = useState("");
  const [repeat, setRepeat] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  function load() {
    setError("");
    api<{ setup: boolean; deployment?: Method }>("status")
      .then((r) => {
        setMethod(r.deployment === "compose" ? "compose" : "cli");
        setSetup(r.setup);
      })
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
      if (setup) sessionStorage.setItem("onboarding", method);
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
        {setup ? (
          <Progress method={method} step={0} />
        ) : (
          <div className="inline">
            <img src="./say-it.png" alt="" width="24" height="24" />
            <strong>Say It</strong>
          </div>
        )}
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
              {setup
                ? method === "compose"
                  ? "容器已启动。密码和配置保存在 Docker 数据卷中。"
                  : "服务已启动。密码和配置保存在启动时指定的数据目录中。"
                : location.host}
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
              {setup ? (
                "桌面端和管理后台共用同一密码。请先设置密码，再开放外部访问。"
              ) : (
                <a href="./Say-It-Setup.html" target="_blank" rel="noopener">
                  查看服务端安装指南 ↗
                </a>
              )}
            </small>
          </>
        )}
      </section>
    </main>
  );
}
