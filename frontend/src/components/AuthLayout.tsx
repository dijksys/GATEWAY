import type { ReactNode } from "react";
import { AlertCircle, CheckCircle2 } from "lucide-react";

interface AuthLayoutProps {
  icon: ReactNode;
  title: string;
  subtitle?: ReactNode;
  tone?: "dark" | "success";
  children: ReactNode;
}

export function AuthLayout({ icon, title, subtitle, tone = "dark", children }: AuthLayoutProps) {
  const iconTone =
    tone === "success"
      ? "border border-emerald-100 bg-emerald-50 text-emerald-600 shadow-sm"
      : "bg-zinc-900 text-white shadow-sm";

  return (
    <div className="flex min-h-screen items-center justify-center bg-zinc-50 px-4 py-12">
      <main className="w-full max-w-md rounded-3xl border border-zinc-200/80 bg-white px-6 py-8 shadow-sm sm:px-8 sm:py-10">
        <header className="text-center">
          <div
            className={`mx-auto mb-5 flex h-12 w-12 items-center justify-center rounded-2xl ${iconTone}`}
          >
            {icon}
          </div>
          <h1 className="text-center text-2xl font-semibold tracking-tight text-zinc-900">
            {title}
          </h1>
          {subtitle ? (
            <p className="mt-2 text-center text-sm leading-relaxed text-zinc-500">{subtitle}</p>
          ) : null}
        </header>
        <div className="mt-7 space-y-5 text-left">{children}</div>
      </main>
    </div>
  );
}

interface FormAlertProps {
  tone?: "error" | "success";
  children: ReactNode;
}

export function FormAlert({ tone = "error", children }: FormAlertProps) {
  const isSuccess = tone === "success";
  const Icon = isSuccess ? CheckCircle2 : AlertCircle;

  return (
    <div
      role={isSuccess ? "status" : "alert"}
      className={`flex items-start gap-2.5 rounded-2xl border px-4 py-3 text-sm ${
        isSuccess
          ? "border-emerald-200/80 bg-emerald-50 text-emerald-800"
          : "border-red-200/80 bg-red-50 text-red-700"
      }`}
    >
      <Icon className="mt-0.5 size-4 shrink-0" />
      <span>{children}</span>
    </div>
  );
}

export const labelClass = "mb-1.5 block text-sm font-medium text-zinc-700";

export const inputClass =
  "w-full rounded-xl border border-zinc-200 bg-white px-4 py-3 text-sm text-zinc-900 outline-none transition placeholder:text-zinc-400 focus:border-zinc-400 focus:ring-4 focus:ring-zinc-900/5 disabled:cursor-not-allowed disabled:bg-zinc-50";

export const primaryButtonClass =
  "inline-flex w-full items-center justify-center gap-2 rounded-xl bg-[#00A859] px-4 py-3 text-sm font-medium text-white shadow-sm transition-colors hover:bg-[#00904C] active:bg-[#007D42] focus:outline-none focus-visible:ring-4 focus-visible:ring-[#00A859]/25 disabled:cursor-not-allowed disabled:bg-[#00A859]/45 disabled:text-white/90 disabled:shadow-none disabled:hover:bg-[#00A859]/45 disabled:active:bg-[#00A859]/45";

export const secondaryButtonClass =
  "inline-flex w-full items-center justify-center gap-2 rounded-xl border border-zinc-200 bg-white px-4 py-3 text-sm font-medium text-zinc-700 transition hover:bg-zinc-50 focus:outline-none focus-visible:ring-4 focus-visible:ring-zinc-900/10 disabled:cursor-not-allowed disabled:opacity-60";
