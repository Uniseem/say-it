// Copyright (c) Meta Platforms, Inc. and affiliates.

import { api } from "./api";

import { useEffect, useState, type CSSProperties } from "react";
import { VStack } from "@astryxdesign/core/Layout";
import { Center } from "@astryxdesign/core/Center";
import { Text, Heading } from "@astryxdesign/core/Text";
import { TextInput } from "@astryxdesign/core/TextInput";
import { Button } from "@astryxdesign/core/Button";
import { Card } from "@astryxdesign/core/Card";
import { Icon } from "@astryxdesign/core/Icon";
import { Banner } from "@astryxdesign/core/Banner";
import { MicrophoneIcon as PackageIcon } from "@heroicons/react/24/outline";

// Standalone auth page paints its own body background (no host shell).
const pageStyle: CSSProperties = {
  minHeight: "100dvh",
  backgroundColor: "var(--color-background-body)",
};
// Cap the column at 400px but let it shrink to fit narrow screens (Stack
// has no maxWidth prop, so it's set here).
const contentStyle: CSSProperties = {
  width: "100%",
  maxWidth: 400,
};

export default function LoginPage() {
  const [setup, setSetup] = useState<boolean>();
  const [confirmPassword, setConfirmPassword] = useState("");
  const [password, setPassword] = useState("");
  const [isLoading, setIsLoading] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    api<{ setup: boolean }>("status")
      .then((r) => setSetup(r.setup))
      .catch(() => setError("服务不可用"));
  }, []);
  const handleSignIn = async () => {
    if (isLoading || setup === undefined) return;
    if (setup && password !== confirmPassword) {
      setError("两次输入的密码不一致");
      return;
    }
    setIsLoading(true);
    try {
      const res = await api<{ token: string }>("login", {
        Setup: setup,
        Password: password,
      });
      sessionStorage.token = res.token;
      location.reload();
    } catch (e) {
      setError((e as Error).message);
      setIsLoading(false);
    }
  };
  return (
    <Center role="main" axis="both" padding={6} style={pageStyle}>
      <VStack gap={4} hAlign="center" style={contentStyle}>
        {/* Logo */}
        <VStack gap={2} hAlign="center">
          <Icon icon={PackageIcon} size="lg" />
          <Text type="body" weight="bold" size="lg">
            Say It
          </Text>
        </VStack>

        {/* Card */}
        <Card padding={8} width="100%">
          <VStack gap={4} hAlign="stretch">
            <VStack gap={1} hAlign="center">
              <Heading level={2} accessibilityLevel={1}>
                {setup ? "初始化服务" : "登录管理后台"}
              </Heading>
              <Text type="body" color="secondary" size="sm">
                {setup
                  ? "设置一个至少 8 字节的密码，桌面端也使用这个密码。"
                  : "使用自托管服务的密码登录。"}
              </Text>
            </VStack>

            {error && <Banner status="error" title={error} container="card" />}

            <TextInput
              label="服务密码"
              value={password}
              onChange={setPassword}
              placeholder="输入密码"
              type="password"
              size="lg"
            />

            {setup && (
              <TextInput
                label="再次输入密码"
                value={confirmPassword}
                onChange={setConfirmPassword}
                type="password"
                size="lg"
              />
            )}
            <Button
              label={setup ? "设置密码并进入" : "登录"}
              isDisabled={!password || setup === undefined}
              variant="primary"
              size="lg"
              isLoading={isLoading}
              onClick={handleSignIn}
            />
          </VStack>
        </Card>
      </VStack>
    </Center>
  );
}
