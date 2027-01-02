import "@fontsource-variable/inter";
import "./snow.css";
import { createRoot } from "react-dom/client";
import App from "./App";
import Login from "./Login";
import { Notifications } from "./ui";

document.documentElement.dataset.theme =
  localStorage.theme ||
  (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
createRoot(document.getElementById("root")!).render(
  <Notifications>{sessionStorage.token ? <App /> : <Login />}</Notifications>,
);
