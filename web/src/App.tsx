import { Activity, useEffect, useState, useRef } from "react";
import { api, leave, errorMessage, type Entry, type Model } from "./api";
import {
  Button,
  ErrorText,
  Icon,
  Loading,
  Modal,
  Search,
  useNotice,
} from "./ui";
import { useSettings } from "./useSettings";
import Models, { type Checks } from "./Models";
import Preferences from "./Preferences";
import Dictionary from "./Dictionary";
import History from "./History";
import Security from "./Security";
import Overview from "./Overview";

const nav = [
  "工作台",
  "转录记录",
  "个人词典",
  "模型连接",
  "写作偏好",
  "安全与存储",
];
const icons = [
  "ChartPieSlice",
  "ClockCounterClockwise",
  "FolderNotch",
  "Broadcast",
  "Notebook",
  "Gear",
];
function shortcuts(key: string, fallback: number[]) {
  try {
    const value = JSON.parse(localStorage.getItem(key) ?? "null");
    if (Array.isArray(value))
      return value.filter((i) => Number.isInteger(i) && nav[i]);
  } catch {}
  return fallback;
}
function relativeTime(t: number) {
  const mins = Math.floor((Date.now() - t) / 60000);
  if (mins < 1) return "刚刚";
  if (mins < 60) return mins + " 分钟前";
  if (mins < 1440) return Math.floor(mins / 60) + " 小时前";
  return new Date(t).toLocaleDateString("zh-CN");
}
export default function App() {
  const { settings, change, dirty, error, reload, retry } = useSettings();
  const [page, setPage] = useState(0),
    [selected, select] = useState("");
  const [models, setModels] = useState<Model>(),
    [modelError, setModelError] = useState("");
  const [checks, setChecks] = useState<Checks>();
  const [rows, setRows] = useState<Entry[]>([]),
    [loading, setLoading] = useState(true),
    [historyError, setHistoryError] = useState("");
  const [left, setLeft] = useState(
      () => matchMedia("(min-width: 900px)").matches,
    ),
    [right, setRight] = useState(
      () => matchMedia("(min-width: 1200px)").matches,
    );
  const [dark, setDark] = useState(() =>
    localStorage.theme
      ? localStorage.theme === "dark"
      : matchMedia("(prefers-color-scheme:dark)").matches,
  );
  const [favorites, setFavorites] = useState(() =>
      shortcuts("favorites", [1, 3]),
    ),
    [recent, setRecent] = useState(() => shortcuts("recent", []));
  const [recents, setRecents] = useState(false),
    [search, setSearch] = useState(false),
    [query, setQuery] = useState("");
  const notice = useNotice(),
    content = useRef<HTMLElement>(null),
    req = useRef(0),
    retention = useRef(0);
  async function loadHistory() {
    const id = ++req.current;
    setLoading(true);
    setHistoryError("");
    try {
      const data = await api<Entry[]>("history");
      if (id === req.current) setRows(data ?? []);
    } catch (e) {
      if (id === req.current) setHistoryError(errorMessage(e));
    } finally {
      if (id === req.current) setLoading(false);
    }
  }
  async function loadModels(first = false) {
    try {
      const result = await api<Model>("models");
      setModels({
        ...result,
        ASRKey: "",
        LLMKey: "",
        StreamModel: result.StreamModel ?? "qwen-audio-4-asr-streaming",
        FileModel: result.FileModel ?? "qwen-audio-4-asr",
        StreamURL: result.StreamURL ?? "",
        FileURL: result.FileURL ?? "",
      });
      setModelError("");
      if (first && !result.HasASR) setPage(3);
    } catch (e) {
      setModelError(errorMessage(e));
    }
  }
  useEffect(() => {
    void loadModels(true);
    const keyboard = (e: KeyboardEvent) => {
      if (e.key === "Escape") closeNav();
      if (
        (e.ctrlKey || e.metaKey) &&
        e.key.toLowerCase() === "k" &&
        !document.querySelector("dialog[open]")
      ) {
        e.preventDefault();
        setSearch(true);
      }
    };
    const resize = () => {
      setLeft(innerWidth >= 900);
      setRight(innerWidth >= 1200);
    };
    const focus = () => {
      void loadHistory();
      void loadModels();
    };
    const timer = setInterval(() => {
      if (!document.hidden) void loadModels();
    }, 30000);
    window.addEventListener("keydown", keyboard);
    window.addEventListener("resize", resize);
    window.addEventListener("focus", focus);
    return () => {
      clearInterval(timer);
      window.removeEventListener("keydown", keyboard);
      window.removeEventListener("resize", resize);
      window.removeEventListener("focus", focus);
    };
  }, []);
  useEffect(() => {
    document.documentElement.dataset.theme = dark ? "dark" : "light";
  }, [dark]);
  useEffect(() => {
    document.title = nav[page] + " | Say It";
    content.current?.scrollTo(0, 0);
  }, [page, selected]);
  useEffect(() => {
    if (settings && !dirty && settings.Retention !== retention.current) {
      retention.current = settings.Retention;
      void loadHistory();
    }
  }, [settings?.Retention, dirty]);
  function closeNav() {
    if (innerWidth < 900) setLeft(false);
    if (innerWidth < 1200) setRight(false);
  }
  function go(i: number, id = "") {
    if (i === 0 || i === 1) void loadHistory();
    select(id);
    setPage(i);
    setSearch(false);
    setQuery("");
    closeNav();
    const next = [i, ...recent.filter((x) => x !== i)].slice(0, 4);
    setRecent(next);
    localStorage.recent = JSON.stringify(next);
  }
  async function logout() {
    try {
      await api("logout", {});
      leave();
    } catch (e) {
      notice(errorMessage(e));
    }
  }
  function toggleStar() {
    const next = favorites.includes(page)
      ? favorites.filter((x) => x !== page)
      : [...favorites, page];
    setFavorites(next);
    localStorage.favorites = JSON.stringify(next);
  }
  const header = (i: number) => (
    <button
      key={i}
      className="nav-item"
      aria-current={page === i ? "page" : undefined}
      onClick={() => go(i)}
    >
      <Icon name={icons[i]} />
      {nav[i]}
    </button>
  );
  const navigation = (
    <>
      <div className="brand">
        <img src="./say-it.png" alt="" width="24" height="24" />
        Say It
      </div>
      <div className="quick">
        <div className="tabs">
          <button aria-pressed={!recents} onClick={() => setRecents(false)}>
            收藏
          </button>
          <button aria-pressed={recents} onClick={() => setRecents(true)}>
            最近
          </button>
        </div>
        {(recents ? recent : favorites).map((i) => (
          <button key={i} className="pin" onClick={() => go(i)}>
            <Icon name="Dot" size={16} />
            {nav[i]}
          </button>
        ))}
        {!(recents ? recent : favorites).length && (
          <small>{recents ? "暂无最近访问" : "点击星标添加收藏"}</small>
        )}
      </div>
      <div className="nav-group">
        <p>语音输入</p>
        {[0, 1, 2].map(header)}
      </div>
      <div className="nav-group">
        <p>服务设置</p>
        {[3, 4, 5].map(header)}
        <button className="nav-item" disabled={dirty} onClick={logout}>
          <Icon name="User" />
          退出登录
        </button>
      </div>
    </>
  );
  const sideInfo = [
    [
      "Broadcast1",
      "实时识别",
      models?.HasASR ? models.StreamModel : "待配置",
      checks?.Realtime,
    ],
    [
      "FolderNotch1",
      "文件识别",
      models?.HasASR ? models.FileModel : "待配置",
      checks?.File,
    ],
    ["ChatsTeardrop", "文字整理", models?.Model || "待配置", checks?.LLM],
    [
      "Notebook1",
      "词典复核",
      models?.Agent?.replace(/\s*\u00b7\s*/g, " ") || "等待复核",
      undefined,
    ],
  ] as const;
  const sync =
    settings && [2, 4, 5].includes(page) && !error ? (
      <small
        title={
          settings.Updated
            ? new Date(settings.Updated).toLocaleString() +
              " " +
              settings.Device
            : undefined
        }
      >
        {dirty
          ? "正在同步"
          : settings.Rev
            ? "已同步 v" + settings.Rev
            : "自动同步"}
      </small>
    ) : null;
  const info = (
    <>
      <section>
        <h2>服务状态</h2>
        {sideInfo.map(([icon, label, detail, ok], i) => (
          <button
            key={label}
            onClick={() => go(i === 3 ? 2 : 3)}
            className="info-row"
          >
            <span className="tile">
              <Icon name={icon} size={16} />
            </span>
            <span>
              {label}
              <small className={ok === false ? "error" : ""}>
                {ok === undefined ? detail : ok ? "测试正常" : "测试失败"}
              </small>
            </span>
          </button>
        ))}
      </section>
      <section>
        <h2>最近转录</h2>
        {rows.slice(0, 5).map((row) => (
          <button
            key={row.ID}
            className="info-row event"
            onClick={() => go(1, row.ID)}
          >
            <Icon
              name={row.Mode === "edit" ? "ChatsTeardrop1" : "Notebook2"}
              size={24}
            />
            <span className="clip">
              {row.Text || row.Raw}
              <small>{relativeTime(row.Created)}</small>
            </span>
          </button>
        ))}
        {!rows.length && (
          <small>
            {historyError || (loading ? "正在加载…" : "还没有转录记录")}
          </small>
        )}
      </section>
      <section>
        <h2>个人词典</h2>
        {settings?.Terms.slice(0, 6).map((t) => (
          <button key={t.Word} className="word clip" onClick={() => go(2)}>
            {t.Word}
          </button>
        ))}
        {!settings?.Terms.length && (
          <button className="word subtle" onClick={() => go(2)}>
            添加词条
          </button>
        )}
      </section>
    </>
  );
  const match = (s: string) =>
    s.toLowerCase().includes(query.trim().toLowerCase());
  const results = nav
    .map((name, i) => ({ name, open: () => go(i) }))
    .filter((x) => match(x.name));
  if (query.trim()) {
    if (settings?.Terms.some((t) => match(t.Word)))
      results.push({ name: "个人词典中的匹配词条", open: () => go(2) });
    for (const r of rows
      .filter((x) => match([x.Raw, x.Text, x.Selection].join(" ")))
      .slice(0, 6))
      results.push({ name: r.Text || r.Raw, open: () => go(1, r.ID) });
  }
  return (
    <div className={"shell" + (left ? " left" : "") + (right ? " right" : "")}>
      {left && <nav aria-label="管理后台">{navigation}</nav>}
      <div className="workspace">
        <header>
          <div className="inline">
            <button
              className="tool"
              aria-label="打开导航"
              aria-expanded={left}
              onClick={() => {
                if (innerWidth < 1200) setRight(false);
                setLeft(!left);
              }}
            >
              <Icon name="Sidebar" />
            </button>
            <button
              className="tool"
              aria-label="收藏当前页"
              aria-pressed={favorites.includes(page)}
              onClick={toggleStar}
            >
              <Icon name="Star" />
            </button>
            <span className="breadcrumb">
              {page < 3 ? "语音输入" : "服务设置"}
              <span>/</span>
              <b>{nav[page]}</b>
            </span>
          </div>
          <div className="inline">
            <button
              className="global-search"
              aria-label="打开搜索"
              onClick={() => setSearch(true)}
            >
              <Icon name="Search" size={16} />
              <span>搜索</span>
              <kbd>⌘K</kbd>
            </button>
            <button
              className="tool"
              aria-label="切换明暗主题"
              onClick={() => {
                localStorage.theme = dark ? "light" : "dark";
                setDark(!dark);
              }}
            >
              <Icon name="Sun" />
            </button>
            <button
              className="tool"
              aria-label="查看历史"
              onClick={() => go(1)}
            >
              <Icon name="ClockCounterClockwise1" />
            </button>
            <button
              className="tool flip"
              aria-label="服务状态"
              aria-expanded={right}
              onClick={() => {
                if (innerWidth < 900) setLeft(false);
                setRight(!right);
              }}
            >
              <Icon name="Sidebar" />
            </button>
          </div>
        </header>
        <main ref={content}>
          {(error || modelError || historyError) && (
            <div className="row alert">
              <ErrorText message={error || modelError || historyError} />
              <div className="inline">
                {dirty && error && <Button onClick={retry}>重试保存</Button>}
                <Button
                  onClick={() => {
                    if (error) void reload();
                    if (modelError) void loadModels();
                    if (historyError) void loadHistory();
                  }}
                >
                  {dirty && error ? "放弃更改并载入" : "重新载入"}
                </Button>
              </div>
            </div>
          )}
          {!settings && !error && <Loading />}
          {settings && page === 0 && (
            <Overview rows={rows} settings={settings} loading={loading} />
          )}
          {settings && (
            <Activity mode={page === 1 ? "visible" : "hidden"}>
              <History
                settings={settings}
                rows={rows}
                loading={loading}
                refresh={loadHistory}
                selected={selected}
                select={select}
              />
            </Activity>
          )}
          {settings && page === 2 && (
            <Dictionary settings={settings} change={change} sync={sync} />
          )}
          {models && (
            <Activity mode={page === 3 ? "visible" : "hidden"}>
              <Models
                saved={models}
                onSave={setModels}
                checks={checks}
                setChecks={setChecks}
              />
            </Activity>
          )}
          {settings && page === 4 && (
            <Preferences settings={settings} change={change} sync={sync} />
          )}
          {settings && page === 5 && (
            <Security
              settings={settings}
              dirty={dirty}
              change={change}
              sync={sync}
              refresh={loadHistory}
            />
          )}
        </main>
      </div>
      {right && <aside className="rail">{info}</aside>}
      {(left || right) && (
        <button className="scrim" aria-label="关闭侧栏" onClick={closeNav} />
      )}
      {search && (
        <Modal
          title="搜索"
          close={() => {
            setQuery("");
            setSearch(false);
          }}
        >
          <form
            onSubmit={(e) => {
              e.preventDefault();
              results[0]?.open();
            }}
          >
            <Search
              label="搜索页面、词条或转录"
              value={query}
              change={setQuery}
            />
            <div className="results">
              {results.map(({ name, open }, i) => (
                <button
                  key={i}
                  type="button"
                  className="word clip"
                  onClick={open}
                >
                  {name}
                </button>
              ))}
              {!results.length && <p>无匹配结果</p>}
            </div>
            <footer>
              <Button
                onClick={() => {
                  setQuery("");
                  setSearch(false);
                }}
              >
                取消
              </Button>
              <Button type="submit" kind="fill" disabled={!results.length}>
                打开
              </Button>
            </footer>
          </form>
        </Modal>
      )}
    </div>
  );
}
