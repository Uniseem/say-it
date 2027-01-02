import { useEffect, useState } from "react";
import { api, errorMessage, type Model } from "./api";
import Models, { type Checks } from "./Models";
import { Block, Button, ErrorText, Field, Loading, useNotice } from "./ui";

export type Method = "cli" | "compose";

export function Progress({ method, step }: { method: Method; step: number }) {
  return (
    <div className="setup-head">
      <div className="row">
        <div className="inline">
          <img src="./say-it.png" width="26" height="26" alt="" />
          <strong>Say It</strong>
        </div>
        <a
          href={"./Say-It-Setup.html#" + method}
          target="_blank"
          rel="noopener"
        >
          {method === "compose" ? "Docker Compose" : "命令行"} 安装指南 ↗
        </a>
      </div>
      <ol className="setup-steps">
        {["服务密码", "模型连接", "连接设备"].map((label, i) => (
          <li
            key={label}
            aria-current={step === i ? "step" : undefined}
            className={i <= step ? "reached" : ""}
          >
            <span>{i < step ? "✓" : i + 1}</span>
            {label}
          </li>
        ))}
      </ol>
    </div>
  );
}

export function Setup({ method }: { method: Method }) {
  const [models, setModels] = useState<Model>();
  const [checks, setChecks] = useState<Checks>();
  const [complete, setComplete] = useState(false);
  const [error, setError] = useState("");
  const notice = useNotice();
  const address = new URL("./", location.href).href.replace(/\/$/, "");
  const local = ["127.0.0.1", "localhost", "[::1]"].includes(location.hostname);
  function load() {
    setError("");
    api<Model>("models")
      .then((m) => {
        setModels({ ...m, ASRKey: "", LLMKey: "" });
        setComplete(m.HasASR);
      })
      .catch((e) => setError(errorMessage(e)));
  }
  useEffect(load, []);
  function done() {
    sessionStorage.removeItem("onboarding");
    location.reload();
  }
  return (
    <main className="setup-page">
      <Progress method={method} step={complete ? 2 : 1} />
      {error ? (
        <>
          <ErrorText message={error} />
          <Button onClick={load}>重新载入</Button>
        </>
      ) : !models ? (
        <Loading />
      ) : complete ? (
        <>
          <Block title="连接桌面端">
            <p>
              在 Mac 或 Windows 上打开 Say
              It，选择「在线服务」，输入服务地址和刚才设置的服务密码。
            </p>
            <Field label="当前访问地址" readOnly value={address} />
            {local && (
              <p className="subtle">
                此地址只适用于当前设备或 SSH
                隧道。在其他设备上连接时，请使用服务器的 HTTPS 地址。
              </p>
            )}
            <div className="inline">
              <Button
                onClick={async () => {
                  try {
                    await navigator.clipboard.writeText(address);
                    notice("已复制服务地址");
                  } catch {
                    notice("请选中上方地址并手动复制");
                  }
                }}
              >
                复制地址
              </Button>
              <Button onClick={() => setComplete(false)}>返回模型配置</Button>
            </div>
          </Block>
          <div className="row">
            <p className="subtle">桌面端直连模型服务。请妥善保管服务密码。</p>
            <Button kind="fill" onClick={done}>
              进入管理后台
            </Button>
          </div>
        </>
      ) : (
        <>
          <Models
            saved={models}
            onSave={(m) => {
              setModels(m);
              setComplete(true);
              window.scrollTo(0, 0);
            }}
            checks={checks}
            setChecks={setChecks}
          />
          <div className="row">
            <p className="subtle">
              已有本机密钥时，也可以稍后通过桌面端登录并同步。
            </p>
            {models.HasASR ? (
              <Button onClick={() => setComplete(true)}>下一步</Button>
            ) : (
              <Button kind="bare" onClick={done}>
                稍后配置
              </Button>
            )}
          </div>
        </>
      )}
    </main>
  );
}
