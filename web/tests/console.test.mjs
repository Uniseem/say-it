import assert from "node:assert/strict";
import { test } from "node:test";
import { preview } from "vite";
import { chromium } from "playwright-core";

test("console workflows with an isolated API", async (t) => {
  const server = await preview({ preview: { host: "127.0.0.1", port: 0 } });
  t.after(() => server.close());
  const browser = await chromium.launch({ channel: "chrome" });
  t.after(() => browser.close());
  const page = await browser.newPage({
    viewport: { width: 1200, height: 800 },
  });
  page.setDefaultTimeout(5000);
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));

  const entry = {
    ID: "sample",
    Mode: "edit",
    Raw: "翻译成英文" + "a".repeat(120),
    Selection: "周五",
    Text: "Friday",
    Style: "自然",
    Format: "纯文本",
    Created: 1700000000000,
    Duration: 1800,
  };
  let settings = {
    Rev: 1,
    Terms: [],
    Styles: {},
    Language: "zh-Hans",
    Retention: 7,
    Preferences: "",
  };
  const responses = {
    status: { setup: false },
    login: { token: "test" },
    models: {
      Region: "cn-beijing",
      Workspace: "",
      StreamModel: "fixture-stream",
      FileModel: "fixture-file",
      StreamURL: "",
      FileURL: "",
      HasASR: true,
      HasLLM: true,
      Base: "https://example.org",
      Model: "fixture",
      Agent: "",
    },
    check: { Realtime: true, File: false, LLM: true },
    versions: [],
    history: [entry],
    redo: { Text: "On Friday" },
  };
  await page.route("**/api/*", async (route) => {
    const req = route.request();
    const op = new URL(req.url()).pathname.split("/").pop();
    if (op === "settings" && req.method() === "POST") {
      const patch = req.postDataJSON();
      if (patch.Rev !== settings.Rev)
        return route.fulfill({ status: 409, json: { error: "版本冲突" } });
      settings = { ...patch, Rev: patch.Rev + 1 };
    }
    return route.fulfill({
      json: op === "settings" ? settings : responses[op],
    });
  });
  const button = (name) => page.getByRole("button", { name, exact: true });
  const field = (name) => page.getByLabel(name, { exact: true });
  const text = (value) => page.getByText(value, { exact: true });
  await page.goto(server.resolvedUrls.local[0]);
  await field("服务密码").fill("fixture");
  await field("服务密码").press("Enter");
  const nav = (name) =>
    page
      .getByRole("navigation")
      .getByRole("button", { name, exact: true })
      .last()
      .click();
  await page.getByRole("heading", { name: "工作台", exact: true }).waitFor();
  await page.getByLabel("统计范围").selectOption("3");
  assert.equal(await page.locator(".point").count(), 3);
  await page.keyboard.press("Control+k");
  await field("搜索页面、词条或转录").fill("模型连接");
  await button("打开").click();
  await button("测试连接").click();
  for (const result of ["实时识别正常", "文件识别失败", "文字整理正常"])
    await text(result).waitFor();
  assert.equal(await field("实时识别模型").inputValue(), "fixture-stream");
  await field("文件识别模型").fill(" ");
  assert.ok(await button("保存模型").isDisabled());
  await field("文件识别模型").fill("custom-file");
  await field("实时端点").fill("wss://example.org/stream");
  assert.ok(await button("保存模型").isDisabled());
  await field("百炼 API Key").fill("fixture");
  assert.ok(await button("保存模型").isEnabled());
  await field("接口地址").fill("https://example.net");
  assert.equal(await text("文件识别失败").count(), 0);
  await page.getByText(/原密钥不会用于新地址/).waitFor();

  await nav("个人词典");
  await field("新词条").fill("Gitea");
  await field("新词条").press("Enter");
  await page.getByText(/已同步\s+v2/).waitFor();
  assert.equal(settings.Terms[0].Word, "Gitea");
  await button("删除 Gitea").click();
  await button("取消").click();
  await page.getByRole("cell", { name: "Gitea", exact: true }).waitFor();

  await page.emulateMedia({ colorScheme: "dark" });
  await page.setViewportSize({ width: 360, height: 740 });
  for (const name of ["写作偏好", "安全与存储", "模型连接", "转录记录"]) {
    await button("打开导航").click();
    await nav(name);
    await page.getByRole("heading", { name, exact: true }).waitFor();
    const overflow = await page
      .getByRole("main")
      .evaluate((el) => el.scrollWidth - el.clientWidth);
    assert.equal(overflow, 0, name);
  }
  await field("搜索记录").fill("周五");
  await button("查看详情").click();
  await text(entry.Raw).waitFor();
  await button("重新整理").click();
  await text("On Friday").waitFor();
  await text(entry.Text).waitFor();
  const width = await page
    .getByRole("main")
    .evaluate((el) => el.scrollWidth - el.clientWidth);
  assert.equal(width, 0);
  await button("打开导航").click();
  await nav("写作偏好");
  await field("全局偏好").fill("本地草稿");
  settings = { ...settings, Rev: 3, Preferences: "远端版本" };
  await text("版本冲突").waitFor();
  assert.equal(await field("全局偏好").inputValue(), "本地草稿");
  const reloaded = page.waitForResponse(
    (res) =>
      res.url().endsWith("/api/settings") && res.request().method() === "GET",
  );
  await button("放弃更改并载入").click();
  await reloaded;
  await page.getByText(/已同步\s+v3/).waitFor();
  assert.equal(await field("全局偏好").inputValue(), "远端版本");
  assert.deepEqual(errors, []);
});
