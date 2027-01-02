import { styleLabel } from "./api";
import { useMemo, useState } from "react";
import { type Entry, type Settings } from "./api";
import { Title, Icon, Loading } from "./ui";

const series = ["转录次数", "语音时长", "成稿字数"];
const types = ["听写纯文本", "听写 MD", "修改纯文本", "修改 MD"];
const format = (n: number) =>
  n.toLocaleString("zh-CN", { maximumFractionDigits: 1 });
const dateKey = (d: Date) =>
  [d.getFullYear(), d.getMonth(), d.getDate()].join("-");
function aggregate(rows: Entry[], settings: Settings, n: number) {
  const now = new Date();
  const days = Array.from({ length: n }, (_, i) => {
    const d = new Date(
      now.getFullYear(),
      now.getMonth(),
      now.getDate() - n + 1 + i,
    );
    return {
      key: dateKey(d),
      day: d.getMonth() + 1 + "/" + d.getDate(),
      values: [
        [0, 0],
        [0, 0],
        [0, 0],
      ],
    };
  });
  const map = new Map(days.map((d) => [d.key, d]));
  const styles = new Map<string, number>();
  const counts = [0, 0, 0, 0],
    totals = [0, 0, 0, 0];
  for (const row of rows) {
    const day = map.get(dateKey(new Date(row.Created)));
    if (!day) continue;
    const edit = Number(row.Mode === "edit");
    const values = [1, row.Duration / 60000, Array.from(row.Text).length];
    values.forEach((v, j) => {
      day.values[j][edit] += v;
      totals[j] += v;
    });
    totals[3] += edit;
    counts[edit * 2 + Number(row.Format === "Markdown")]++;
    const name = styleLabel(settings, row.Style);
    styles.set(name, (styles.get(name) || 0) + 1);
  }
  return {
    days,
    counts,
    totals,
    styles: Array.from(styles)
      .sort((a, b) => b[1] - a[1])
      .slice(0, 7),
  };
}
type Day = ReturnType<typeof aggregate>["days"][number];
function Trend({ days }: { days: Day[] }) {
  const [index, setIndex] = useState(0),
    [hover, setHover] = useState<number>();
  const data = days.map((d) =>
    d.values[index].map((n) => (index === 1 ? n * 60 : n)),
  );
  const unit = ["次", "秒", "字"][index];
  const step = Math.ceil(Math.max(1, ...data.flat()) / 3);
  const x = (i: number) =>
    days.length === 1 ? 300 : (600 * i) / (days.length - 1);
  const y = (v: number) => 210 - (v * 70) / step;
  function path(k: number) {
    return data
      .map((d, i) => {
        const end = x(i) + " " + y(d[k]);
        if (data.length === 1) return "M0 " + y(d[k]) + " H600";
        if (!i) return "M0 " + y(d[k]);
        const mid = (x(i - 1) + x(i)) / 2;
        return (
          "C" +
          mid +
          " " +
          y(data[i - 1][k]) +
          " " +
          mid +
          " " +
          y(d[k]) +
          " " +
          end
        );
      })
      .join(" ");
  }
  const point = hover !== undefined && data[hover] ? hover : undefined;
  return (
    <section className="block trend">
      <div className="inline trend-nav">
        <div className="tabs">
          {series.map((s, i) => (
            <button
              key={s}
              aria-pressed={i === index}
              onClick={() => setIndex(i)}
            >
              {s}
            </button>
          ))}
        </div>
        <div className="inline legend">
          <span>听写</span>
          <span>修改</span>
        </div>
      </div>
      <div className="plot">
        <div className="axis">
          {[3, 2, 1, 0].map((v) => (
            <span key={v}>{format(v * step)}</span>
          ))}
        </div>
        <div className="timeline">
          <svg
            width="100%"
            height="100%"
            viewBox="0 0 600 210"
            preserveAspectRatio="none"
            aria-hidden="true"
          >
            <defs>
              <linearGradient id="shade" x2="0" y2="1">
                <stop stopColor="currentColor" stopOpacity=".07" />
                <stop offset="1" stopColor="currentColor" stopOpacity="0" />
              </linearGradient>
            </defs>
            <path d={path(0) + " L600 210 L0 210 Z"} fill="url(#shade)" />
            {[0, 1].map((k) => (
              <path
                key={k}
                d={path(k)}
                vectorEffect="non-scaling-stroke"
                stroke={k ? "var(--cyan)" : "currentColor"}
                strokeDasharray={k ? "3 4" : undefined}
                strokeWidth="1.4"
                fill="none"
              />
            ))}
            {data.map((v, i) =>
              v.map((n, k) =>
                n || days.length === 1 ? (
                  <circle
                    key={i + "-" + k}
                    cx={x(i)}
                    cy={y(n)}
                    r={i === point || days.length === 1 ? 4 : 2}
                    fill={k ? "var(--cyan)" : "currentColor"}
                  />
                ) : null,
              ),
            )}
          </svg>
          {days.map((d, i) => (
            <button
              key={d.key}
              className="point"
              style={{
                left:
                  days.length === 1
                    ? 0
                    : Math.max(0, ((i - 0.5) * 100) / (days.length - 1)) + "%",
                width:
                  days.length === 1
                    ? "100%"
                    : (i === 0 || i === days.length - 1 ? 50 : 100) /
                        (days.length - 1) +
                      "%",
              }}
              onMouseEnter={() => setHover(i)}
              onMouseLeave={() => setHover(undefined)}
              onFocus={() => setHover(i)}
              onBlur={() => setHover(undefined)}
              aria-label={
                d.day +
                " 听写 " +
                format(data[i][0]) +
                unit +
                " 修改 " +
                format(data[i][1]) +
                unit
              }
            />
          ))}
          {point !== undefined && (
            <div
              className="hint"
              style={{ left: Math.max(24, Math.min(76, x(point) / 6)) + "%" }}
            >
              {days[point].day}
              <br />
              听写　{format(data[point][0])} {unit}
              <br />
              修改　{format(data[point][1])} {unit}
            </div>
          )}
          <div className="dates">
            {days.map(
              (d, i) =>
                i % Math.ceil(days.length / 7) === 0 && (
                  <span key={i} style={{ left: x(i) / 6 + "%" }}>
                    {d.day}
                  </span>
                ),
            )}
          </div>
        </div>
      </div>
    </section>
  );
}
export default function Overview({
  rows,
  settings,
  loading,
}: {
  rows: Entry[];
  settings: Settings;
  loading: boolean;
}) {
  const [range, setRange] = useState(7);
  const n = Math.min(range, settings.Retention);
  const { days, totals, counts, styles } = useMemo(
    () => aggregate(rows, settings, n),
    [rows, settings, n],
  );
  const max = Math.max(1, ...days.map((d) => d.values[1][0] + d.values[1][1]));
  const step = Math.ceil(max / 3);
  let stop = 0;
  const slices = counts
    .map((count, i) => {
      const start = stop;
      stop += (100 * count) / (totals[0] || 1);
      return "var(--slice" + i + ") " + start + "% " + stop + "%";
    })
    .join(",");
  return (
    <>
      <Title
        action={
          <label className="period">
            <select
              aria-label="统计范围"
              value={n}
              onChange={(e) => setRange(Number(e.target.value))}
            >
              {[...new Set([1, 3, 7, 14, 30, n])]
                .filter((v) => v <= settings.Retention)
                .sort((a, b) => a - b)
                .map((v) => (
                  <option key={v} value={v}>
                    {v === 1 ? "今天" : "近 " + v + " 天"}
                  </option>
                ))}
            </select>
            <Icon name="ArrowLineDown" size={16} />
          </label>
        }
      >
        工作台
      </Title>
      {loading && !rows.length ? (
        <Loading />
      ) : (
        <div className="dashboard">
          {[...series, "选区修改"].map((name, i) => (
            <section className="metric" key={name}>
              <h2>{name}</h2>
              <div className="row">
                <strong>{format(totals[i])}</strong>
                <span>{["次", "分钟", "字", "次"][i]}</span>
              </div>
            </section>
          ))}
          <Trend days={days} />
          <section className="block styles">
            <h2>写作风格</h2>
            {!styles.length ? (
              <p className="empty">暂无记录</p>
            ) : (
              <div className="style-rows">
                {styles.map(([name, count]) => (
                  <div
                    className="row"
                    key={name}
                    title={name + " " + count + " 次"}
                  >
                    <span className="clip">{name}</span>
                    <meter
                      aria-label={name}
                      min={0}
                      max={totals[0]}
                      value={count}
                    />
                  </div>
                ))}
              </div>
            )}
          </section>
          <section className="block bars">
            <h2>每日语音时长（分钟）</h2>
            <div className="plot">
              <div className="axis">
                {[3, 2, 1, 0].map((v) => (
                  <span key={v}>{step * v}</span>
                ))}
              </div>
              <div className="histogram">
                {days.map((d, i) => {
                  const v = d.values[1][0] + d.values[1][1];
                  return (
                    <div
                      key={d.key}
                      title={d.day + " " + format(v * 60) + " 秒"}
                    >
                      <i
                        style={{
                          height: (100 * v) / (3 * step) + "%",
                          background: "var(--bar" + (i % 6) + ")",
                        }}
                      />
                      {i % Math.ceil(days.length / 7) === 0 && (
                        <span>{d.day}</span>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>
          </section>
          <section className="block distribution">
            <h2>转录类型</h2>
            <div className="breakdown">
              <div
                className="donut"
                style={{
                  background: totals[0]
                    ? "conic-gradient(" + slices + ")"
                    : "var(--line)",
                }}
              />
              <div>
                {types.map((t, i) => (
                  <div key={t}>
                    <i style={{ background: "var(--slice" + i + ")" }} />
                    {t}
                    <span>{format((100 * counts[i]) / (totals[0] || 1))}%</span>
                  </div>
                ))}
              </div>
            </div>
          </section>
        </div>
      )}
    </>
  );
}
