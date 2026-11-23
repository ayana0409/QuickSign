"use client";

import React, { useEffect } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { ArrowLeft, CircleNotch, LockKey } from "@phosphor-icons/react";
import { PortalShell } from "@/components/layout/portal-shell";
import { DoubleBezelCard } from "@/components/ui/double-bezel-card";
import { useAuth } from "@/features/auth/context/auth-context";
import { useTranslation } from "@/i18n/language-context";
import { uiStyles } from "@/styles/ui.styles";

export default function AdminLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  const router = useRouter();
  const { user, isAuthenticated, isBootstrapping } = useAuth();
  const { t } = useTranslation();

  useEffect(() => {
    if (!isBootstrapping && !isAuthenticated) {
      router.replace("/login");
    }
  }, [isBootstrapping, isAuthenticated, router]);

  if (isBootstrapping || !user) {
    return (
      <main className="min-h-[100dvh] flex flex-col items-center justify-center gap-3 px-4">
        <CircleNotch size={28} weight="light" className="animate-spin text-emerald-400" />
        <p className="text-sm text-zinc-400">{t.common.checkingSession}</p>
      </main>
    );
  }

  // Enforce Admin role guard in UI before rendering any admin views or fetching admin APIs.
  if (!user.isAdmin) {
    return (
      <main className="min-h-[100dvh] flex items-center justify-center px-4 py-12">
        <div className="w-full max-w-md">
          <DoubleBezelCard>
            <div className="space-y-5 text-center">
              <div className="mx-auto flex h-14 w-14 items-center justify-center rounded-2xl bg-rose-500/10 text-rose-400 ring-1 ring-rose-500/25">
                <LockKey size={26} weight="duotone" />
              </div>
              <div className="space-y-2">
                <span className={uiStyles.badge.danger}>
                  {t.admin.accessDenied.badge}
                </span>
                <h1 className={uiStyles.typography.sectionTitle}>
                  {t.admin.accessDenied.title}
                </h1>
                <p className={uiStyles.typography.bodyMuted}>
                  {t.admin.accessDenied.description}
                </p>
              </div>
              <div className="flex justify-center pt-1">
                <Link href="/overview" className={uiStyles.button.ghostPill}>
                  <ArrowLeft size={15} weight="light" />
                  <span>{t.admin.accessDenied.backButton}</span>
                </Link>
              </div>
            </div>
          </DoubleBezelCard>
        </div>
      </main>
    );
  }

  return <PortalShell>{children}</PortalShell>;
}
