"use client";

import { useState, useEffect, useRef, useCallback } from "react";
import PropTypes from "prop-types";
import { Modal, Button, Input } from "@/shared/components";

/**
 * Antigravity (ACP) connect modal.
 *
 * The Google login is owned by the official `agy acp --login`, running inside
 * the VansGo host. This modal relays it to the browser:
 *
 *   1. POST /api/oauth/antigravity-acp/login/start → the server spawns the CLI,
 *      which prints the Google authorization URL and waits on stdin.
 *   2. The user opens the URL, signs in with Google, and pastes the
 *      authorization code (or the full redirect URL) here.
 *   3. POST /api/oauth/antigravity-acp/login/submit → the server writes the
 *      code to the CLI's stdin; the CLI exchanges it and stores the
 *      credential on the host's DATA_DIR. The connection is then registered.
 *
 * One credential per host: the token never passes through the VansGo database.
 */

const PHASES = {
  booting: "booting",
  alreadyConnected: "alreadyConnected",
  waitingCode: "waitingCode",
  submitting: "submitting",
  success: "success",
  failed: "failed",
};

export default function AntigravityACPAuthModal({ isOpen, providerInfo, onSuccess, onClose }) {
  const [phase, setPhase] = useState(PHASES.booting);
  const [loginId, setLoginId] = useState(null);
  const [authUrl, setAuthUrl] = useState("");
  const [code, setCode] = useState("");
  const [reason, setReason] = useState(null);
  const [successInfo, setSuccessInfo] = useState(null);
  // hasOnSuccess entra no JSX: ler onSuccessRef durante o render viola
  // react-hooks/refs (guard do CI).
  const [hasOnSuccess, setHasOnSuccess] = useState(typeof onSuccess === "function");
  const loginIdRef = useRef(null);
  const isOpenRef = useRef(isOpen);
  const onSuccessRef = useRef(onSuccess);
  const onCloseRef = useRef(onClose);
  const inputRef = useRef(null);

  useEffect(() => {
    isOpenRef.current = isOpen;
    onSuccessRef.current = onSuccess;
    onCloseRef.current = onClose;
    // Intentional: mirrors the prop into state so render never reads a ref.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setHasOnSuccess(typeof onSuccess === "function");
  });

  const cancelLogin = useCallback(async (id) => {
    if (!id) return;
    try {
      await fetch("/api/oauth/antigravity-acp/login/cancel", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ loginId: id }),
        keepalive: true,
      });
    } catch {
      // Best effort: the server also expires the session on its own.
    }
  }, []);

  // Closing the modal mid-flow releases the pending CLI process.
  const handleClose = useCallback(() => {
    if (phase === PHASES.waitingCode || phase === PHASES.submitting) {
      cancelLogin(loginIdRef.current);
    }
    onCloseRef.current?.();
  }, [phase, cancelLogin]);

  useEffect(() => {
    if (!isOpen) return;
    // Intentional reset when the modal (re)opens: a closed modal starts a
    // fresh login, so stale code/url from a previous attempt must not leak.
    /* eslint-disable react-hooks/set-state-in-effect */
    setPhase(PHASES.booting);
    setLoginId(null);
    setAuthUrl("");
    setCode("");
    setReason(null);
    setSuccessInfo(null);
    /* eslint-enable react-hooks/set-state-in-effect */

    let cancelled = false;
    (async () => {
      try {
        const res = await fetch("/api/oauth/antigravity-acp/login/start", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          signal: AbortSignal.timeout(45000),
        });
        const data = await res.json();
        if (cancelled || !isOpenRef.current) return;
        if (!res.ok) throw new Error(data.error || "Could not start the Antigravity login");
        if (data.loggedIn) {
          // Signed in on the host, but the VansGo connection may not exist
          // yet (e.g. credential copied in). Register it so the provider
          // shows up as active and the catalog is listed.
          try {
            await fetch("/api/oauth/antigravity-acp/connect", { method: "POST" });
          } catch {
            // Status alone is still useful if the connect call fails.
          }
          if (cancelled || !isOpenRef.current) return;
          setSuccessInfo({ email: data.email, models: Array.isArray(data.models) ? data.models.length : null });
          setPhase(PHASES.alreadyConnected);
          onSuccessRef.current?.();
          return;
        }
        loginIdRef.current = data.loginId;
        setLoginId(data.loginId);
        setAuthUrl(data.url || "");
        setPhase(PHASES.waitingCode);
        // Focus the paste field once the URL is on screen.
        setTimeout(() => inputRef.current?.focus?.(), 50);
      } catch (err) {
        if (cancelled || !isOpenRef.current) return;
        setReason(err.message || "Could not start the Antigravity login");
        setPhase(PHASES.failed);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [isOpen]);

  const submit = useCallback(async () => {
    const trimmed = code.trim();
    if (!trimmed || !loginId) return;
    setPhase(PHASES.submitting);
    setReason(null);
    try {
      const res = await fetch("/api/oauth/antigravity-acp/login/submit", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ loginId, code: trimmed }),
        signal: AbortSignal.timeout(90000),
      });
      const data = await res.json();
      if (!res.ok) {
        // A finished/expired session cannot be resumed: back to a fresh start.
        if (res.status === 404 || res.status === 409) {
          setReason(data.error || "Login session expired. Start again.");
          setPhase(PHASES.failed);
          return;
        }
        // Rejected code: stay on the same login so the user can paste again
        // (the CLI already exited, so a new start is required).
        setReason(data.error || "Google rejected the code");
        setPhase(PHASES.failed);
        return;
      }
      setSuccessInfo({ email: data.connection?.email || null, models: data.models ?? null });
      setPhase(PHASES.success);
      onSuccessRef.current?.();
    } catch (err) {
      setReason(err.message || "Login failed");
      setPhase(PHASES.failed);
    }
  }, [code, loginId]);

  const title = `Connect ${providerInfo?.name || "Antigravity"}`;

  return (
    <Modal isOpen={isOpen} title={title} onClose={handleClose} size="lg">
      <div className="flex flex-col gap-4">
        {(phase === PHASES.booting || phase === PHASES.submitting) && (
          <div className="flex items-center gap-2 px-3 py-2 border border-border rounded-lg bg-sidebar/50">
            <span className="material-symbols-outlined text-base text-primary animate-spin">
              progress_activity
            </span>
            <span className="text-sm">
              {phase === PHASES.submitting
                ? "Completing the sign-in with Google…"
                : "Starting the Antigravity CLI login…"}
            </span>
          </div>
        )}

        {phase === PHASES.waitingCode && (
          <div className="space-y-4">
            <ol className="space-y-3 text-sm">
              <li className="space-y-2">
                <p className="font-medium">1. Open this link and sign in with Google</p>
                <div className="flex items-center gap-2">
                  <a
                    href={authUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="flex-1 truncate rounded-lg border border-border bg-sidebar/50 px-3 py-2 font-mono text-xs text-primary hover:underline"
                    title={authUrl}
                  >
                    {authUrl}
                  </a>
                  <Button
                    variant="ghost"
                    className="shrink-0 px-2"
                    onClick={() => window.open(authUrl, "_blank", "noopener,noreferrer")}
                    title="Open in a new tab"
                    aria-label="Open the Google sign-in link"
                  >
                    <span className="material-symbols-outlined text-[16px]">open_in_new</span>
                  </Button>
                </div>
                <p className="text-xs text-text-muted">
                  Antigravity asks to continue in the browser. After signing in, Google shows an
                  authorization code (or redirects to a page whose URL contains it).
                </p>
              </li>
              <li className="space-y-2">
                <p className="font-medium">2. Paste the authorization code here</p>
                <Input
                  ref={inputRef}
                  value={code}
                  onChange={(e) => setCode(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") submit();
                  }}
                  placeholder="4/0Axxxx… or the full https://antigravity.google/oauth… URL"
                  autoComplete="off"
                  spellCheck={false}
                />
                <p className="text-xs text-text-muted">
                  The code goes straight to the Antigravity CLI on this host, which exchanges it
                  with Google. Nothing is stored in the VansGo database.
                </p>
              </li>
            </ol>
            <Button onClick={submit} fullWidth disabled={!code.trim()}>
              Sign in
            </Button>
          </div>
        )}

        {(phase === PHASES.success || phase === PHASES.alreadyConnected) && (
          <div className="bg-green-50 dark:bg-green-900/20 p-3 rounded-lg border border-green-200 dark:border-green-800 text-sm text-green-800 dark:text-green-200 space-y-1">
            <p>
              {phase === PHASES.alreadyConnected
                ? "This host is already signed in to Antigravity."
                : "Connected successfully."}
            </p>
            {successInfo?.email && <p className="text-xs">Account: {successInfo.email}</p>}
            {successInfo?.models != null && (
              <p className="text-xs">{successInfo.models} models available.</p>
            )}
            {phase === PHASES.alreadyConnected && hasOnSuccess && (
              <p className="text-xs">The connection is registered and ready to use.</p>
            )}
          </div>
        )}

        {phase === PHASES.failed && (
          <div className="space-y-3">
            <div className="bg-red-50 dark:bg-red-900/20 p-3 rounded-lg border border-red-200 dark:border-red-800">
              <p className="text-sm text-red-600 dark:text-red-400 break-words">{reason}</p>
            </div>
            <div className="flex gap-2">
              <Button onClick={() => handleClose()} variant="ghost" fullWidth>
                Close
              </Button>
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
}

AntigravityACPAuthModal.propTypes = {
  isOpen: PropTypes.bool.isRequired,
  providerInfo: PropTypes.object,
  onSuccess: PropTypes.func,
  onClose: PropTypes.func.isRequired,
};
