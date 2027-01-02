import assert from "node:assert/strict";
import { test } from "node:test";
import { resolve } from "node:path";
import { preview } from "vite";
import { chromium } from "playwright-core";

test("Compose and CLI first login", async (t) => {
  const server = await preview({ preview: { host: "127.0.0.1", port: 0 } });
  t.after(() => server.close());
  const browser = await chromium.launch({ channel: "chrome" });
  t.after(() => browser.close());
  const errors = [];
  for (const method of ["compose", "cli"]) {
    const page = await browser.newPage({
      viewport: { width: 1190, height: 930 },
    });
    page.setDefaultTimeout(5000);
    page.on("pageerror", (e) => errors.push(e.message));
    const button = (name) => page.getByRole("button", { name, exact: true });
    const field = (name) => page.getByLabel(name, { exact: true });
    const shot = async (name) => {
      if (process.env.SETUP_PREVIEWS)
        await page.screenshot({
          path: resolve(
            process.env.SETUP_PREVIEWS,
            method + "-" + name + ".png",
          ),
          fullPage: true,
        });
    };
    const fits = async () =>
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      );
    await page.setViewportSize({ width: 360, height: 780 });
    const isCLI = method === "cli";
    let saved = false;
    await page.route("**/api/*", async (route) => {
      const req = route.request();
      const op = new URL(req.url()).pathname.split("/").pop();
      if (op === "login")
        assert.deepEqual(req.postDataJSON(), { Password: "fixture-password" });
      if (op === "models" && req.method() === "POST") {
        assert.equal(req.postDataJSON().ASRKey, "fixture");
        saved = true;
      }
      const responses = {
        status: { setup: false },
        login: { token: "fixture", onboarding: method },
        models: {
          Region: "cn-beijing",
          Workspace: "",
          StreamModel: "live",
          FileModel: "file",
          StreamURL: "",
          FileURL: "",
          Model: "alias",
          Base: "https://api.deepseek.com",
          HasASR: saved,
          HasLLM: saved,
        },
        history: [],
        settings: {
          Language: "zh-Hans",
          Rev: 1,
          Styles: {},
          Terms: [],
          Retention: 7,
          Preferences: "",
        },
      };
      await route.fulfill({ json: responses[op] });
    });
    await page.goto(server.resolvedUrls.local[0]);
    await page.getByText("登录管理后台").waitFor();
    await shot("password");
    await fits();
    await field("服务密码").fill("fixture-password");
    await button("登录").click();
    await field("百炼 API Key").waitFor();
    await page
      .getByText(isCLI ? "命令行部署" : "Docker Compose", { exact: true })
      .waitFor();
    await fits();
    await page.setViewportSize({ width: 1190, height: 930 });
    await shot("models");
    await field("百炼 API Key").fill("fixture");
    await field("DeepSeek API Key").fill("fixture");
    await button("保存模型").click();
    await field("当前访问地址").waitFor();
    await shot("connect");
    assert.equal(
      await field("当前访问地址").inputValue(),
      server.resolvedUrls.local[0].slice(0, -1),
    );
    await button("进入管理后台").click();
    await page.getByRole("heading", { name: "工作台", exact: true }).waitFor();
    await page.close();
  }
  assert.deepEqual(errors, []);
});
