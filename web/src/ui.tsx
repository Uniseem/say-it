import {
  createContext,
  useState,
  useContext,
  useEffect,
  useRef,
  type ReactNode,
  type InputHTMLAttributes,
  type ButtonHTMLAttributes,
} from "react";
import { errorMessage } from "./api";

export function Icon({ name, size = 20 }: { name: string; size?: number }) {
  return (
    <img
      width={size}
      height={size}
      className="icon"
      alt=""
      src={"./snow/" + name + ".svg"}
    />
  );
}
export function Button({
  children,
  kind = "outline",
  type = "button",
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & {
  kind?: "outline" | "fill" | "bare" | "small";
}) {
  return (
    <button type={type} className={"button " + kind} {...props}>
      {children}
    </button>
  );
}
export function Field({
  label,
  onChange,
  ...props
}: Omit<InputHTMLAttributes<HTMLInputElement>, "onChange"> & {
  label: string;
  onChange?: (s: string) => void;
}) {
  return (
    <label className="field">
      {label}
      <input {...props} onChange={(e) => onChange?.(e.target.value)} />
    </label>
  );
}
export function Select({
  label,
  value,
  onChange,
  options,
  disabled,
}: {
  label: string;
  value: string;
  options: { value: string; label: string }[];
  disabled?: boolean;
  onChange: (v: string) => void;
}) {
  return (
    <label className="field">
      {label}
      <select
        disabled={disabled}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      >
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {o.label}
          </option>
        ))}
      </select>
    </label>
  );
}
export function Block({
  title,
  action,
  children,
}: {
  title: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="block">
      <div className="row">
        <h2>{title}</h2>
        {action}
      </div>
      {children}
    </section>
  );
}
export function Title({
  children,
  action,
}: {
  children: ReactNode;
  action?: ReactNode;
}) {
  return (
    <div className="row title">
      <h1>{children}</h1>
      {action}
    </div>
  );
}
export function Loading() {
  return (
    <p role="status" className="empty">
      正在加载…
    </p>
  );
}
export function ErrorText({ message }: { message: string }) {
  return message ? (
    <p className="error" role="alert">
      {message}
    </p>
  ) : null;
}
export function Modal({
  title,
  children,
  close,
  busy = false,
}: {
  title: string;
  children: ReactNode;
  close: () => void;
  busy?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    return () => dialog.close();
  }, []);
  return (
    <dialog
      aria-label={title}
      ref={ref}
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) close();
      }}
      onClick={(e) => {
        if (!busy && e.target === ref.current && e.clientX !== 0) {
          const b = ref.current.getBoundingClientRect();
          if (
            e.clientX < b.left ||
            e.clientX > b.right ||
            e.clientY < b.top ||
            e.clientY > b.bottom
          )
            close();
        }
      }}
    >
      <h2>{title}</h2>
      {children}
    </dialog>
  );
}
export function Confirm({
  title,
  body,
  accept,
  onConfirm,
  onClose,
}: {
  title: string;
  body: string;
  accept: string;
  onConfirm: () => void | Promise<void>;
  onClose: () => void;
}) {
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  async function run() {
    setBusy(true);
    try {
      await onConfirm();
      onClose();
    } catch (e) {
      setError(errorMessage(e));
      setBusy(false);
    }
  }
  return (
    <Modal title={title} close={onClose} busy={busy}>
      <p className="confirm-copy">{body}</p>
      <ErrorText message={error} />
      <footer>
        <Button onClick={onClose} disabled={busy}>
          取消
        </Button>
        <Button kind="fill" disabled={busy} onClick={run}>
          {busy ? "处理中…" : accept}
        </Button>
      </footer>
    </Modal>
  );
}
const Notice = createContext<(message: string) => void>(() => {});
export const useNotice = () => useContext(Notice);
export function Notifications({ children }: { children: ReactNode }) {
  const [message, setMessage] = useState("");
  useEffect(() => {
    if (message) {
      const id = setTimeout(() => setMessage(""), 2200);
      return () => clearTimeout(id);
    }
  }, [message]);
  return (
    <Notice.Provider value={setMessage}>
      {children}
      <aside role="region" aria-label="Notifications" className="notifications">
        <div role="status">{message}</div>
      </aside>
    </Notice.Provider>
  );
}
export function Search({
  label,
  value,
  change,
}: {
  label: string;
  value: string;
  change: (s: string) => void;
}) {
  return (
    <label className="search">
      <Icon name="Search" size={16} />
      <input
        aria-label={label}
        type="search"
        placeholder={label}
        value={value}
        onChange={(e) => change(e.target.value)}
      />
    </label>
  );
}
