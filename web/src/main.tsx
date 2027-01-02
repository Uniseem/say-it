import "@fontsource-variable/inter";
import "./snow.css";
import { createRoot } from "react-dom/client";
import { Setup } from "./Setup";
import App from "./App";
import Login from "./Login";
import { Notifications } from "./ui";

document.documentElement.dataset.theme =
  localStorage.theme ||
  (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
const method = sessionStorage.getItem("onboarding");
createRoot(document.getElementById("root")!).render(
  <Notifications>
    {!sessionStorage.token ? (
      <Login />
    ) : method === "compose" || method === "cli" ? (
      <Setup method={method} />
    ) : (
      <App />
    )}
  </Notifications>,
);
