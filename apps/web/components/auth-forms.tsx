"use client";
import { zodResolver } from "@hookform/resolvers/zod";
import { Webhook } from "lucide-react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import * as React from "react";
import { useForm, type FieldValues, type Path, type UseFormSetError } from "react-hook-form";
import type * as z from "zod/mini";
import { ApiError, api, setSession } from "@/lib/api/client";
import type { Session } from "@/lib/api/types";
import { loginSchema, signupSchema } from "@/lib/schemas";
import { Button, FormField, Input } from "./ui/primitives";

function AuthFrame({ title, children, footer }: { title: string; children: React.ReactNode; footer: React.ReactNode }) {
  return (
    <main className="flex min-h-dvh items-center justify-center px-4 py-10">
      <div className="w-full max-w-sm">
        <div className="mb-6 flex items-center gap-2 text-md font-semibold">
          <span className="flex h-7 w-7 items-center justify-center rounded-md bg-accent text-accent-fg">
            <Webhook size={16} strokeWidth={2} aria-hidden />
          </span>
          Hookline
        </div>
        <div className="rounded-lg border border-line bg-surface p-6 shadow-sm">
          <h1 className="mb-5 text-lg font-semibold">{title}</h1>
          {children}
        </div>
        <p className="mt-4 text-center text-sm text-fg-muted">{footer}</p>
      </div>
    </main>
  );
}

function useNext() {
  const params = useSearchParams();
  const next = params.get("next");
  // Only allow same-site relative paths (no open redirect).
  return next && next.startsWith("/") && !next.startsWith("//") ? next : "/";
}

function applyServerErrors<T extends FieldValues>(err: unknown, setError: UseFormSetError<T>, setFormError: (s: string) => void) {
  if (err instanceof ApiError) {
    if (err.problem.errors) {
      for (const [k, v] of Object.entries(err.problem.errors)) setError(k as Path<T>, { message: v });
    }
    setFormError(err.problem.detail || err.problem.title);
  } else setFormError("Network error. Is the API running?");
}

export function LoginForm() {
  const router = useRouter();
  const next = useNext();
  const [formError, setFormError] = React.useState("");
  const { register, handleSubmit, setError, formState } = useForm<z.infer<typeof loginSchema>>({ resolver: zodResolver(loginSchema) });
  const onSubmit = handleSubmit(async (v) => {
    setFormError("");
    try {
      setSession(await api<Session>("/v1/auth/login", { method: "POST", body: v }));
      router.replace(next);
    } catch (e) {
      applyServerErrors(e, setError, setFormError);
    }
  });
  return (
    <AuthFrame title="Sign in" footer={<>No account? <Link className="text-accent-text underline underline-offset-2" href="/signup">Create one</Link></>}>
      <form onSubmit={onSubmit} className="flex flex-col gap-4" noValidate>
        <FormField id="email" label="Email" error={formState.errors.email?.message}>
          <Input type="email" autoComplete="email" autoFocus {...register("email")} />
        </FormField>
        <FormField id="password" label="Password" error={formState.errors.password?.message}>
          <Input type="password" autoComplete="current-password" {...register("password")} />
        </FormField>
        {formError && (
          <p role="alert" className="rounded-md border border-failing/30 bg-failing-soft px-3 py-2 text-sm text-failing">
            {formError}
          </p>
        )}
        <Button type="submit" variant="primary" size="lg" disabled={formState.isSubmitting}>
          {formState.isSubmitting ? "Signing in…" : "Sign in"}
        </Button>
      </form>
    </AuthFrame>
  );
}

export function SignupForm() {
  const router = useRouter();
  const [formError, setFormError] = React.useState("");
  const { register, handleSubmit, setError, formState } = useForm<z.infer<typeof signupSchema>>({ resolver: zodResolver(signupSchema) });
  const onSubmit = handleSubmit(async (v) => {
    setFormError("");
    try {
      setSession(await api<Session>("/v1/auth/signup", { method: "POST", body: v }));
      router.replace("/");
    } catch (e) {
      applyServerErrors(e, setError, setFormError);
    }
  });
  return (
    <AuthFrame title="Create your workspace" footer={<>Already have an account? <Link className="text-accent-text underline underline-offset-2" href="/login">Sign in</Link></>}>
      <form onSubmit={onSubmit} className="flex flex-col gap-4" noValidate>
        <FormField id="tenant_name" label="Workspace name" error={formState.errors.tenant_name?.message}>
          <Input autoComplete="organization" autoFocus {...register("tenant_name")} />
        </FormField>
        <FormField id="email" label="Email" error={formState.errors.email?.message}>
          <Input type="email" autoComplete="email" {...register("email")} />
        </FormField>
        <FormField id="password" label="Password" hint="At least 10 characters." error={formState.errors.password?.message}>
          <Input type="password" autoComplete="new-password" {...register("password")} />
        </FormField>
        {formError && (
          <p role="alert" className="rounded-md border border-failing/30 bg-failing-soft px-3 py-2 text-sm text-failing">
            {formError}
          </p>
        )}
        <Button type="submit" variant="primary" size="lg" disabled={formState.isSubmitting}>
          {formState.isSubmitting ? "Creating…" : "Create workspace"}
        </Button>
      </form>
    </AuthFrame>
  );
}
