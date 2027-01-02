package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"unicode/utf8"

	"github.com/Uniseem/say-it/internal/server"
	"golang.org/x/term"
)

func initialize(api *server.API, password string, compose bool) error {
	initialized, err := api.Initialized()
	if err != nil {
		return err
	}
	if initialized {
		if password != "" {
			fmt.Fprintln(os.Stderr, "Using the saved password. Change it in the Web console.")
		}
		return nil
	}
	if compose || password != "" {
		return api.Initialize([]byte(password))
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("first start needs a terminal or -password. The service has not been exposed")
	}
	state, err := term.GetState(fd)
	if err != nil {
		return err
	}
	interrupts := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(interrupts, os.Interrupt, syscall.SIGTERM)
	defer func() { signal.Stop(interrupts); close(done) }()
	go func() {
		select {
		case <-interrupts:
			term.Restore(fd, state)
			os.Exit(130)
		case <-done:
		}
	}()
	fmt.Fprintln(os.Stderr, "Say It  |  首次设置 / First run")
	fmt.Fprintln(os.Stderr, "桌面端与管理后台共用一个密码。输入时不显示字符。")
	fmt.Fprintln(os.Stderr, "Choose a shared desktop and console password (8–72 UTF-8 bytes). Input is hidden.")
	read := func(prompt string) ([]byte, error) {
		fmt.Fprint(os.Stderr, prompt)
		value, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return value, err
	}
	for {
		first, err := read("服务密码 / Password: ")
		if err != nil {
			return err
		}
		if len(first) < 8 || len(first) > 72 || len(bytes.TrimSpace(first)) == 0 || !utf8.Valid(first) {
			clear(first)
			fmt.Fprintln(os.Stderr, "请输入 8 至 72 字节的非空白密码。 / Use 8–72 UTF-8 bytes, not just spaces.")
			continue
		}
		second, err := read("确认密码 / Confirm: ")
		if err != nil {
			clear(first)
			return err
		}
		match := bytes.Equal(first, second)
		clear(second)
		if !match {
			clear(first)
			fmt.Fprintln(os.Stderr, "两次输入不一致，请重试。 / Passwords do not match. Try again.")
			continue
		}
		err = api.Initialize(first)
		clear(first)
		if err == nil {
			fmt.Fprintln(os.Stderr, "密码已设置，请按下方地址打开管理后台。 / Password saved. Open the console URL below.")
		}
		return err
	}
}
