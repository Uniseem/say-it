import { useEffect, useState, type ReactNode } from "react";
import {
  api,
  presets,
  customLabel,
  stamp,
  errorMessage,
  type Settings,
  type SettingsProps,
} from "./api";
import {
  Button,
  Title,
  Block,
  Select,
  Field,
  Modal,
  Confirm,
  Loading,
  ErrorText,
} from "./ui";
const languages = [
  { value: "zh-Hans", label: "简体中文（中英混排）" },
  { value: "zh-Hant", label: "繁體中文" },
  { value: "en", label: "English" },
  { value: "ru", label: "Русский" },
  { value: "uk", label: "Українська" },
];
const descriptions = [
  "用正式的书面语表达原意。",
  "保留语气和句式，去掉口头语和重复。",
  "精简重复内容，保留关键信息。",
  "以简明文言表达原意，保留人名、数字和术语。",
];

function Versions({
  settings,
  change,
  close,
}: SettingsProps & { close: () => void }) {
  const [rows, setRows] = useState<Settings[]>(),
    [restore, setRestore] = useState<Settings>(),
    [error, setError] = useState("");
  useEffect(() => {
    let live = true;
    api<Settings[]>("versions")
      .then((r) => {
        if (live) setRows(r);
      })
      .catch((e) => {
        if (live) setError(errorMessage(e));
      });
    return () => {
      live = false;
    };
  }, [settings.Rev]);
  if (restore)
    return (
      <Confirm
        title={"恢复版本 " + restore.Rev + "？"}
        body="将恢复全局偏好和自定义风格，并生成新版本。你仍可以从版本记录找回当前内容。"
        accept="恢复"
        onClose={() => setRestore(undefined)}
        onConfirm={() => {
          change({ Preferences: restore.Preferences, Styles: restore.Styles });
          close();
        }}
      />
    );
  return (
    <Modal title="偏好版本" close={close}>
      <ErrorText message={error} />
      {!rows && !error && <Loading />}
      {rows?.length === 0 && (
        <p className="empty">
          保存全局偏好或自定义风格后，这里会显示历史版本。
        </p>
      )}
      {rows?.map((row) => (
        <div className="row item" key={row.Rev}>
          <div className="grow">
            <strong>版本 {row.Rev}</strong>　{row.Device}
            <small>{stamp(row.Updated)}</small>
            <p className="copy">{row.Preferences || "未设置全局偏好"}</p>
            <small>
              {Object.values(row.Styles)
                .map((x) => x.Name)
                .join("、")}
            </small>
          </div>
          <Button
            kind="bare"
            disabled={row.Rev === settings.Rev}
            onClick={() => setRestore(row)}
          >
            {row.Rev === settings.Rev ? "当前版本" : "恢复"}
          </Button>
        </div>
      ))}
      <footer>
        <Button kind="fill" onClick={close}>
          完成
        </Button>
      </footer>
    </Modal>
  );
}
export default function Preferences({
  settings: s,
  change,
  sync,
}: SettingsProps & { sync: ReactNode }) {
  const [versions, setVersions] = useState(false),
    [edit, setEdit] = useState<string>(),
    [remove, setRemove] = useState(false);
  const [name, setName] = useState(""),
    [instruction, setInstruction] = useState("");
  const styles = Object.entries(s.Styles),
    key = name.trim(),
    taken = presets.includes(key) || Object.hasOwn(s.Styles, key);
  function open(id = "") {
    setName(s.Styles[id]?.Name || "");
    setInstruction(s.Styles[id]?.Instruction || "");
    setEdit(id);
  }
  function close() {
    setEdit(undefined);
    setRemove(false);
  }
  function save() {
    change({
      Styles: {
        ...s.Styles,
        [edit || key]: { Name: key, Instruction: instruction },
      },
    });
    close();
  }
  return (
    <>
      <Title action={sync}>写作偏好</Title>
      <Block title="语言与表达">
        <Select
          label="主语言"
          options={languages}
          value={s.Language || "zh-Hans"}
          onChange={(Language) => change({ Language })}
        />
        <label className="field">
          全局偏好
          <textarea
            aria-label="全局偏好"
            rows={3}
            placeholder="例如，中文句末加句号，英文缩写保留大写。"
            value={s.Preferences}
            onChange={(e) => change({ Preferences: e.target.value })}
          />
        </label>
      </Block>
      <Block
        title="写作风格"
        action={
          <Button onClick={() => open()} disabled={styles.length >= 60}>
            添加风格
          </Button>
        }
      >
        <div>
          {styles.map(([id, x]) => (
            <div key={id} className="row item">
              <div className="grow">
                {customLabel(x.Name)}
                <small className="clip">{x.Instruction}</small>
              </div>
              <Button kind="small" onClick={() => open(id)}>
                编辑
              </Button>
            </div>
          ))}
          {presets.map((preset, i) => (
            <div key={preset} className="row item">
              <div className="grow">
                {preset}
                <small>{descriptions[i]}</small>
              </div>
              <span className="small label">内置</span>
            </div>
          ))}
        </div>
      </Block>
      <div className="row inset">
        <h2>偏好版本</h2>
        <Button onClick={() => setVersions(true)}>查看记录</Button>
      </div>
      {versions && (
        <Versions
          settings={s}
          change={change}
          close={() => setVersions(false)}
        />
      )}
      {edit !== undefined && !remove && (
        <Modal title={edit ? "编辑风格" : "添加风格"} close={close}>
          <Field
            label="风格名称"
            readOnly={!!edit}
            value={name}
            onChange={setName}
            placeholder="例如，会议纪要"
          />
          {!edit && taken && <ErrorText message="这个名称已被使用" />}
          <label className="field">
            风格说明
            <textarea
              rows={3}
              value={instruction}
              onChange={(e) => setInstruction(e.target.value)}
            />
          </label>
          <footer>
            {edit && (
              <Button kind="bare" onClick={() => setRemove(true)}>
                删除风格
              </Button>
            )}
            <Button onClick={close}>取消</Button>
            <Button
              kind="fill"
              disabled={
                !key ||
                !instruction.trim() ||
                (edit ? !Object.hasOwn(s.Styles, edit) : taken)
              }
              onClick={save}
            >
              {edit ? "保存" : "添加"}
            </Button>
          </footer>
        </Modal>
      )}
      {edit && remove && (
        <Confirm
          title="删除风格？"
          body={"将从所有设备移除“" + name + "”。"}
          accept="删除"
          onClose={() => setRemove(false)}
          onConfirm={() => {
            const Styles = { ...s.Styles };
            delete Styles[edit];
            change({ Styles });
            close();
          }}
        />
      )}
    </>
  );
}
