"use client";

import React, { useEffect } from "react";
import { useRouter } from "next/navigation";
import { CircleNotch } from "@phosphor-icons/react";
import { PortalShell } from "@/components/layout/portal-shell";
import { useAuth } from "@/features/auth/context/auth-context";
import { useTranslation } from "@/i18n/language-context";

export default function DashboardLayout({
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

  return <PortalShell>{children}</PortalShell>;
}
