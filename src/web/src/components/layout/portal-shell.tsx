"use client";

import React, { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import {
  CaretLeft,
  CaretRight,
  Certificate,
  ChartBar,
  ChartLineUp,
  FileMagnifyingGlass,
  Files,
  HardDrives,
  Key,
  PenNib,
  ShieldCheck,
  ShieldWarning,
  SignOut,
} from "@phosphor-icons/react";
import { clsx } from "clsx";
import { LanguageSwitcher } from "@/components/ui/language-switcher";
import { useAuth } from "@/features/auth/context/auth-context";
import { useTranslation } from "@/i18n/language-context";
import { uiStyles } from "@/styles/ui.styles";

const SIDEBAR_STORAGE_KEY = "qs_sidebar_collapsed";

export function PortalShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const { user, logout } = useAuth();
  const { t } = useTranslation();

  const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
  const [mobileHeaderHidden, setMobileHeaderHidden] = useState(false);
  const lastScrollYRef = useRef(0);

  // Restore non-sensitive desktop sidebar preference after hydration
  useEffect(() => {
    try {
      const saved = window.localStorage.getItem(SIDEBAR_STORAGE_KEY);
      if (saved === "1") {
        setSidebarCollapsed(true);
      }
    } catch {
      // Ignore storage access errors in restricted browser contexts
    }
  }, []);

  // Auto-hide mobile header & nav on scroll down; reveal immediately on scroll up
  useEffect(() => {
    let ticking = false;

    const handleScroll = () => {
      if (ticking) return;
      ticking = true;

      window.requestAnimationFrame(() => {
        const currentY = Math.max(0, window.scrollY);
        const delta = currentY - lastScrollYRef.current;

        if (currentY < 48) {
          setMobileHeaderHidden(false);
        } else if (delta > 8 && currentY > 64) {
          setMobileHeaderHidden(true);
        } else if (delta < -8) {
          setMobileHeaderHidden(false);
        }

        lastScrollYRef.current = currentY;
        ticking = false;
      });
    };

    lastScrollYRef.current = Math.max(0, window.scrollY);
    window.addEventListener("scroll", handleScroll, { passive: true });
    return () => {
      window.removeEventListener("scroll", handleScroll);
    };
  }, []);

  const toggleSidebar = () => {
    setSidebarCollapsed((prev) => {
      const next = !prev;
      try {
        window.localStorage.setItem(SIDEBAR_STORAGE_KEY, next ? "1" : "0");
      } catch {
        // Ignore storage write errors
      }
      return next;
    });
  };

  if (!user) {
    return null;
  }

  const userNavItems = [
    { href: "/overview", label: t.dashboard.nav.overview, icon: ChartBar },
    { href: "/sign", label: t.dashboard.nav.sign, icon: PenNib },
    { href: "/certificates", label: t.dashboard.nav.certificates, icon: Certificate },
    { href: "/api-keys", label: t.dashboard.nav.apiKeys, icon: Key },
    { href: "/documents", label: t.dashboard.nav.documents, icon: Files },
  ];

  const adminNavItems = user.isAdmin
    ? [
        {
          href: "/admin/statistics",
          label: t.admin.nav.statistics,
          icon: ChartLineUp,
        },
        {
          href: "/admin/certificates",
          label: t.admin.nav.certificates,
          icon: ShieldWarning,
        },
        {
          href: "/admin/storage",
          label: t.admin.nav.storage,
          icon: HardDrives,
        },
      ]
    : [];

  const handleLogout = async () => {
    await logout();
    router.replace("/login");
  };

  const collapseLabel = sidebarCollapsed
    ? t.common.expandSidebar
    : t.common.collapseSidebar;

  return (
    <div className={uiStyles.layout.dashboardShell}>
      {/* Desktop Collapsible Sidebar */}
      <aside
        className={clsx(
          uiStyles.layout.dashboardSidebar,
          sidebarCollapsed ? "lg:w-20 p-3" : "lg:w-64 p-5"
        )}
      >
        <div className="space-y-6">
          <div
            className={clsx(
              "flex items-center gap-2",
              sidebarCollapsed ? "flex-col justify-center" : "justify-between px-1"
            )}
          >
            <Link
              href="/overview"
              title={t.common.brandName}
              className="flex items-center gap-3 min-w-0"
            >
              <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-emerald-500/10 ring-1 ring-emerald-500/25">
                <ShieldCheck size={20} weight="duotone" className="text-emerald-400" />
              </div>
              {!sidebarCollapsed && (
                <span className="text-base font-semibold tracking-tight text-white truncate">
                  {t.common.brandName}
                </span>
              )}
            </Link>

            <button
              type="button"
              onClick={toggleSidebar}
              aria-label={collapseLabel}
              aria-expanded={!sidebarCollapsed}
              title={collapseLabel}
              className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-white/[0.04] text-zinc-400 ring-1 ring-white/[0.08] transition-colors hover:bg-white/[0.08] hover:text-white cursor-pointer"
            >
              {sidebarCollapsed ? (
                <CaretRight size={16} weight="bold" />
              ) : (
                <CaretLeft size={16} weight="bold" />
              )}
            </button>
          </div>

          <nav className="space-y-1">
            {userNavItems.map((item) => {
              const Icon = item.icon;
              const active =
                pathname === item.href || pathname.startsWith(`${item.href}/`);
              return (
                <Link
                  key={item.href}
                  href={item.href}
                  title={sidebarCollapsed ? item.label : undefined}
                  aria-label={item.label}
                  className={clsx(
                    uiStyles.nav.itemBase,
                    sidebarCollapsed && "justify-center px-0",
                    active ? uiStyles.nav.itemActive : uiStyles.nav.itemInactive
                  )}
                >
                  <Icon size={18} weight={active ? "duotone" : "light"} className="shrink-0" />
                  {!sidebarCollapsed && <span className="truncate">{item.label}</span>}
                </Link>
              );
            })}
          </nav>

          {adminNavItems.length > 0 && (
            <div className="pt-4 border-t border-white/[0.06] space-y-1">
              {!sidebarCollapsed && (
                <div className="flex items-center justify-between px-3 pb-1">
                  <span className="text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
                    {t.admin.nav.sectionTitle}
                  </span>
                  <span className={uiStyles.nav.adminBadge}>
                    {t.admin.nav.badge}
                  </span>
                </div>
              )}
              {adminNavItems.map((item) => {
                const Icon = item.icon;
                const active =
                  pathname === item.href || pathname.startsWith(`${item.href}/`);
                return (
                  <Link
                    key={item.href}
                    href={item.href}
                    title={sidebarCollapsed ? item.label : undefined}
                    aria-label={item.label}
                    className={clsx(
                      uiStyles.nav.itemBase,
                      sidebarCollapsed && "justify-center px-0",
                      active
                        ? uiStyles.nav.adminItemActive
                        : uiStyles.nav.itemInactive
                    )}
                  >
                    <Icon size={18} weight={active ? "duotone" : "light"} className="shrink-0" />
                    {!sidebarCollapsed && <span className="truncate">{item.label}</span>}
                  </Link>
                );
              })}
            </div>
          )}

          <div className="pt-4 border-t border-white/[0.06]">
            <Link
              href="/verify"
              title={sidebarCollapsed ? t.dashboard.nav.verifyPublic : undefined}
              aria-label={t.dashboard.nav.verifyPublic}
              className={clsx(
                uiStyles.nav.itemBase,
                uiStyles.nav.itemInactive,
                sidebarCollapsed && "justify-center px-0"
              )}
            >
              <FileMagnifyingGlass size={18} weight="light" className="shrink-0" />
              {!sidebarCollapsed && (
                <span className="truncate">{t.dashboard.nav.verifyPublic}</span>
              )}
            </Link>
          </div>
        </div>

        <div className="space-y-3 pt-6 border-t border-white/[0.06]">
          {!sidebarCollapsed && (
            <div className="px-2">
              <p className="text-sm font-medium text-white truncate">
                {user.userName}
              </p>
              <p className="text-xs text-zinc-500 truncate">{user.email ?? ""}</p>
            </div>
          )}
          <div
            className={clsx(
              "flex items-center gap-2",
              sidebarCollapsed ? "flex-col" : "justify-between"
            )}
          >
            <LanguageSwitcher />
            <button
              type="button"
              onClick={handleLogout}
              title={sidebarCollapsed ? t.common.logout : undefined}
              aria-label={t.common.logout}
              className={clsx(
                uiStyles.button.dangerPill,
                sidebarCollapsed && "w-full px-0"
              )}
            >
              <SignOut size={15} weight="light" className="shrink-0" />
              {!sidebarCollapsed && <span>{t.common.logout}</span>}
            </button>
          </div>
        </div>
      </aside>

      {/* Mobile Auto-Hide Top Header & Horizontal Nav */}
      <header
        className={clsx(
          "lg:hidden sticky top-0 z-20 border-b border-white/[0.06] bg-[#050507]/90 backdrop-blur-xl transition-transform duration-300 ease-[cubic-bezier(0.32,0.72,0,1)] will-change-transform",
          mobileHeaderHidden
            ? "-translate-y-full pointer-events-none"
            : "translate-y-0"
        )}
      >
        <div className="flex items-center justify-between px-4 py-3">
          <Link href="/overview" className="flex items-center gap-2.5">
            <ShieldCheck size={22} weight="duotone" className="text-emerald-400" />
            <span className="text-base font-semibold text-white">
              {t.common.brandName}
            </span>
          </Link>
          <div className="flex items-center gap-2">
            <LanguageSwitcher />
            <button
              type="button"
              onClick={handleLogout}
              aria-label={t.common.logout}
              className={uiStyles.button.dangerPill}
            >
              <SignOut size={15} weight="light" />
            </button>
          </div>
        </div>

        <nav className="flex items-center gap-1.5 overflow-x-auto px-4 pb-3">
          {userNavItems.map((item) => {
            const Icon = item.icon;
            const active =
              pathname === item.href || pathname.startsWith(`${item.href}/`);
            return (
              <Link
                key={item.href}
                href={item.href}
                className={clsx(
                  "inline-flex min-h-[40px] shrink-0 items-center gap-2 rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors",
                  active
                    ? "bg-emerald-500/15 text-emerald-300 ring-1 ring-emerald-500/30"
                    : "bg-white/[0.03] text-zinc-400 ring-1 ring-white/[0.06]"
                )}
              >
                <Icon size={15} weight={active ? "duotone" : "light"} />
                <span>{item.label}</span>
              </Link>
            );
          })}
          {adminNavItems.map((item) => {
            const Icon = item.icon;
            const active =
              pathname === item.href || pathname.startsWith(`${item.href}/`);
            return (
              <Link
                key={item.href}
                href={item.href}
                className={clsx(
                  "inline-flex min-h-[40px] shrink-0 items-center gap-2 rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors",
                  active
                    ? "bg-amber-500/15 text-amber-300 ring-1 ring-amber-500/30"
                    : "bg-white/[0.03] text-zinc-400 ring-1 ring-white/[0.06]"
                )}
              >
                <Icon size={15} weight={active ? "duotone" : "light"} />
                <span>{item.label}</span>
              </Link>
            );
          })}
        </nav>
      </header>

      <main className={uiStyles.layout.dashboardMain}>
        <div className={uiStyles.layout.dashboardContent}>{children}</div>
      </main>
    </div>
  );
}
