"use client";

import { Github, Menu, X } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";

const links = [
  { href: "/quick-start/", label: "快速开始" },
  { href: "/docs/", label: "文档" },
  { href: "/#features", label: "功能" },
];

export function SiteHeader() {
  const [open, setOpen] = useState(false);

  return (
    <header className="sticky top-0 z-50 w-full border-b bg-background/95 backdrop-blur supports-[backdrop-filter]:bg-background/60">
      <div className="mx-auto flex h-14 max-w-6xl items-center justify-between px-6">
        <a href="/" className="flex items-center gap-2" aria-label="7dtd-admin 首页">
          <span className="flex size-7 items-center justify-center rounded-md bg-primary font-mono text-[10px] font-semibold text-primary-foreground">
            7D
          </span>
          <span className="font-semibold tracking-tight">7dtd-admin</span>
        </a>

        <nav className="hidden items-center gap-6 md:flex" aria-label="主导航">
          {links.map((link) => (
            <a
              key={link.href}
              href={link.href}
              className="text-sm text-muted-foreground transition-colors hover:text-foreground"
            >
              {link.label}
            </a>
          ))}
        </nav>

        <div className="hidden items-center gap-2 md:flex">
          <Button variant="ghost" size="icon" asChild>
            <a
              href="http://10.254.95.104/wanghaoyu/7daytodie-admin"
              target="_blank"
              rel="noreferrer"
              aria-label="查看源码"
            >
              <Github />
            </a>
          </Button>
        </div>

        <Button
          variant="ghost"
          size="icon"
          className="md:hidden"
          aria-label={open ? "关闭菜单" : "打开菜单"}
          aria-expanded={open}
          onClick={() => setOpen((value) => !value)}
        >
          {open ? <X /> : <Menu />}
        </Button>
      </div>

      {open ? (
        <nav className="border-t px-6 py-4 md:hidden" aria-label="移动端导航">
          <div className="flex flex-col gap-1">
            {links.map((link) => (
              <Button
                key={link.href}
                variant="ghost"
                className="justify-start"
                asChild
                onClick={() => setOpen(false)}
              >
                <a href={link.href}>{link.label}</a>
              </Button>
            ))}
          </div>
        </nav>
      ) : null}
    </header>
  );
}
