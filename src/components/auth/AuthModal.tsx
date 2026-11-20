'use client';

import React, { useEffect, useRef, useState } from 'react';
import Image from 'next/image';
import { useAuthStore } from '@/store/useAuthStore';
import { useProgressStore } from '@/store/useProgressStore';
import { useSettingsStore } from '@/store/useSettingsStore';
import { translations } from '@/lib/translations';
import { X, Lock, Mail, User, Info, Eye, EyeOff } from 'lucide-react';
import { api } from '@/lib/api';
import { safeHttpUrl } from '@/lib/safe-url';
import { useRouter } from 'next/navigation';

interface AuthModalProps {
  isOpen: boolean;
  onClose: () => void;
}

function localizeAuthError(message: string | null): string {
  switch (message) {
    case 'email, password, and name are required':
      return 'Заполните имя, email и пароль.';
    case 'password must contain at least 8 characters':
      return 'Пароль должен содержать минимум 8 символов.';
    case 'password must contain at least one letter and one digit':
      return 'Пароль должен содержать хотя бы одну букву и одну цифру.';
    case 'invalid email or password':
      return 'Неверный email или пароль.';
    case 'email is not verified':
    case 'Email is not verified':
      return 'Этот email ещё не подтверждён.';
    default:
      return message || 'Не удалось выполнить действие. Попробуйте ещё раз.';
  }
}

export const AuthModal: React.FC<AuthModalProps> = ({ isOpen, onClose }) => {
  const [isRegister, setIsRegister] = useState(false);
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [name, setName] = useState('');
  const [notice, setNotice] = useState<string | null>(null);
  const [resending, setResending] = useState(false);
  const [resendStatus, setResendStatus] = useState<string | null>(null);
  const [showPassword, setShowPassword] = useState(false);
  const dialogRef = useRef<HTMLDivElement>(null);
  const errorRef = useRef<HTMLDivElement>(null);
  const returnFocusRef = useRef<HTMLElement | null>(null);

  const { login, register, oauthLogin, isLoading, error, errorCode, verificationEmail, clearError } = useAuthStore();
  const { setCandidateName } = useProgressStore();
  const { locale } = useSettingsStore();
  const t = translations[locale].auth;
  const router = useRouter();
  const onCloseRef = useRef(onClose);
  useEffect(() => {
    onCloseRef.current = onClose;
  });

  const finishAuth = () => {
    onCloseRef.current();
    router.push('/dashboard');
  };

  useEffect(() => {
    if (!isOpen) return;
    returnFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const dialog = dialogRef.current;
    const focusable = () =>
      Array.from(
        dialog?.querySelectorAll<HTMLElement>(
          'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'
        ) || []
      ).filter((element) => element.offsetParent !== null);
    const first = focusable()[0];
    first?.focus();

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        onCloseRef.current();
        return;
      }
      if (event.key !== 'Tab') return;
      const elements = focusable();
      if (elements.length === 0) return;
      const firstElement = elements[0];
      const lastElement = elements[elements.length - 1];
      if (event.shiftKey && document.activeElement === firstElement) {
        event.preventDefault();
        lastElement.focus();
      } else if (!event.shiftKey && document.activeElement === lastElement) {
        event.preventDefault();
        firstElement.focus();
      }
    };

    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('keydown', onKeyDown);
      returnFocusRef.current?.focus();
    };
  }, [isOpen]);

  useEffect(() => {
    if (error) errorRef.current?.focus();
  }, [error]);

  if (!isOpen) return null;

  const isEmailNotVerified = errorCode === 'email_not_verified';
  const isRegistrationConflict =
    isRegister && Boolean(error?.toLowerCase().includes('unable to register'));

  const resendVerificationEmail = async () => {
    if (!email.trim()) {
      setResendStatus('Сначала укажите email.');
      return;
    }
    setResending(true);
    setResendStatus(null);
    try {
      await api.resendVerificationByEmail(email.trim());
      setResendStatus(
        'Если аккаунт существует и ещё не подтверждён, мы отправили новое письмо. Проверьте «Входящие» и «Спам». Используйте последнее письмо — старые ссылки перестают действовать.'
      );
    } catch (err) {
      setResendStatus(
        err instanceof Error ? err.message : 'Не удалось отправить письмо. Попробуйте позже.'
      );
    } finally {
      setResending(false);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    clearError();
    setResendStatus(null);
    if (isRegister) {
      const ok = await register(email, password, name);
      if (ok) {
        setCandidateName(name);
        finishAuth();
      }
    } else {
      const ok = await login(email, password);
      if (ok) {
        const u = useAuthStore.getState().user;
        if (u) setCandidateName(u.name);
        finishAuth();
      }
    }
  };

  // Helper to parse JWT payload from real Google credential
  const parseJwt = (token: string) => {
    try {
      const base64Url = token.split('.')[1];
      const base64 = base64Url.replace(/-/g, '+').replace(/_/g, '/');
      const jsonPayload = decodeURIComponent(
        atob(base64)
          .split('')
          .map((c) => '%' + ('00' + c.charCodeAt(0).toString(16)).slice(-2))
          .join('')
      );
      return JSON.parse(jsonPayload);
    } catch {
      return null;
    }
  };

  const startOAuthFlow = async (provider: 'google' | 'apple' | 'vk' | 'yandex') => {
    clearError();
    setNotice(null);
    const redirectUri = `${window.location.origin}/auth/callback`;
    try {
      const response = await api.startOAuth({ provider, action: 'login', redirectUri });
      const targetUrl = safeHttpUrl(response.url);
      if (!targetUrl) {
        throw new Error('Некорректный URL внешней авторизации');
      }
      window.location.href = targetUrl;
    } catch (err) {
      setNotice(err instanceof Error ? err.message : 'Не удалось начать OAuth-авторизацию');
    }
  };

  const handleOAuthLogin = async (provider: 'google' | 'apple' | 'vk' | 'yandex') => {
    await startOAuthFlow(provider);
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/70 backdrop-blur-sm animate-in fade-in duration-200">
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby="auth-modal-title"
        className="relative max-h-[calc(100dvh-2rem)] w-full max-w-md overflow-y-auto bg-[#0E1012] border border-neutral-800 rounded-3xl p-6 sm:p-8 text-white shadow-2xl"
      >
        {/* Close Button */}
        <button
          onClick={onClose}
          className="absolute top-5 right-5 p-2 rounded-full text-neutral-400 hover:text-white hover:bg-neutral-800 transition-colors"
          aria-label="Close"
        >
          <X className="w-5 h-5" />
        </button>

        {/* Title */}
        <div className="flex items-center gap-3 mb-6">
          <div className="w-11 h-11 rounded-2xl bg-[#0E1012] border border-neutral-800 flex items-center justify-center p-1.5 shadow-sm shrink-0">
            <Image
              src="/det-owl-v2.svg"
              alt="DET Academy"
              width={32}
              height={32}
              className="w-full h-full object-contain"
            />
          </div>
          <div>
            <h2 id="auth-modal-title" className="text-xl font-bold text-white tracking-tight">
              {isRegister ? t.registerTitle : t.loginTitle}
            </h2>
            <p className="text-xs text-neutral-400">
              DET Academy • Duolingo English Test Prep
            </p>
          </div>
        </div>

        {/* Mode Switcher Tabs */}
        <div className="flex bg-neutral-900 p-1 rounded-2xl border border-neutral-800 mb-6">
          <button
            type="button"
            onClick={() => {
              setIsRegister(false);
              clearError();
            }}
            className={`flex-1 py-2 text-xs font-bold rounded-xl transition-all ${
              !isRegister ? 'bg-white text-black shadow-sm' : 'text-neutral-400 hover:text-white'
            }`}
          >
            {t.loginTab}
          </button>
          <button
            type="button"
            onClick={() => {
              setIsRegister(true);
              clearError();
            }}
            className={`flex-1 py-2 text-xs font-bold rounded-xl transition-all ${
              isRegister ? 'bg-white text-black shadow-sm' : 'text-neutral-400 hover:text-white'
            }`}
          >
            {t.registerTab}
          </button>
        </div>

        {error && (
          <div
            ref={errorRef}
            role="alert"
            tabIndex={-1}
            className="mb-4 p-3 bg-red-950/80 border border-red-800 text-red-300 text-xs rounded-xl outline-none"
          >
            <p>
              {isEmailNotVerified
                ? 'Этот email ещё не подтверждён. Подтвердите его, чтобы войти, или запросите новое письмо.'
                : isRegistrationConflict
                  ? 'Не удалось создать аккаунт. Возможно, он уже существует — войдите или запросите новое письмо.'
                  : error}
            </p>
            {(isEmailNotVerified || isRegistrationConflict) && (
              <div className="mt-2 flex flex-wrap gap-2">
                <button
                  type="button"
                  onClick={() => void resendVerificationEmail()}
                  disabled={resending}
                  className="rounded-lg border border-red-400/40 bg-red-500/10 px-3 py-1.5 font-bold text-red-100 disabled:opacity-50"
                >
                  {resending ? 'Отправляем...' : 'Отправить письмо ещё раз'}
                </button>
                {isRegistrationConflict && (
                  <button
                    type="button"
                    onClick={() => {
                      setIsRegister(false);
                      clearError();
                      setResendStatus(null);
                    }}
                    className="rounded-lg border border-neutral-600 px-3 py-1.5 font-bold text-neutral-200"
                  >
                    Войти
                  </button>
                )}
              </div>
            )}
            {resendStatus && (
              <p className="mt-2 text-[11px] leading-relaxed text-red-100/80" role="status">
                {resendStatus}
              </p>
            )}
          </div>
        )}

        {verificationEmail && (
          <div role="status" aria-live="polite" className="mb-4 p-4 bg-emerald-950/80 border border-emerald-800 text-emerald-200 text-xs rounded-xl space-y-2">
            <p className="font-semibold text-white">Проверьте вашу почту</p>
            <p className="leading-relaxed">
              Мы отправили письмо со ссылкой для подтверждения на{' '}
              <span className="font-semibold text-white">{verificationEmail}</span>.
              Перейдите по ссылке из письма, чтобы активировать аккаунт и войти.
            </p>
            <div className="flex flex-wrap gap-2 pt-1">
              <button
                type="button"
                onClick={() => void resendVerificationEmail()}
                disabled={resending}
                className="rounded-lg border border-emerald-400/40 bg-emerald-500/10 px-3 py-1.5 font-bold text-emerald-100 disabled:opacity-50"
              >
                {resending ? 'Отправляем...' : 'Отправить письмо ещё раз'}
              </button>
              <button
                type="button"
                onClick={() => {
                  setIsRegister(false);
                  clearError();
                  setResendStatus(null);
                }}
                className="rounded-lg border border-neutral-600 px-3 py-1.5 font-bold text-neutral-200"
              >
                Перейти ко входу
              </button>
            </div>
            {resendStatus && (
              <p className="text-[11px] leading-relaxed text-emerald-100/80" role="status">
                {resendStatus}
              </p>
            )}
          </div>
        )}

        {notice && (
          <div role="status" aria-live="polite" className="mb-4 p-3 bg-blue-950/80 border border-blue-800 text-blue-300 text-xs rounded-xl flex items-start gap-2 animate-in fade-in duration-150">
            <Info className="w-4 h-4 shrink-0 mt-0.5 text-blue-400" />
            <div className="flex-1 leading-relaxed">{notice}</div>
            <button
              type="button"
              onClick={() => setNotice(null)}
              className="text-neutral-400 hover:text-white px-1 text-sm font-bold"
              title="Закрыть"
            >
              ×
            </button>
          </div>
        )}

        {/* Form */}
        <form onSubmit={handleSubmit} className="space-y-4">
          {isRegister && (
            <div>
              <label htmlFor="auth-name" className="block text-xs font-semibold text-neutral-300 mb-1.5">
                {t.nameLabel}
              </label>
              <div className="relative">
                <User className="absolute left-3.5 top-3 w-4 h-4 text-neutral-500" />
                <input
                  id="auth-name"
                  name="name"
                  type="text"
                  autoComplete="name"
                  required
                  placeholder={t.namePlaceholder}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="w-full bg-neutral-900 border border-neutral-800 rounded-xl pl-10 pr-4 py-2.5 text-sm text-white placeholder-neutral-500 focus:outline-none focus:border-[#D2F544]"
                />
              </div>
            </div>
          )}

          <div>
            <label htmlFor="auth-email" className="block text-xs font-semibold text-neutral-300 mb-1.5">
              {t.emailLabel}
            </label>
            <div className="relative">
              <Mail className="absolute left-3.5 top-3 w-4 h-4 text-neutral-500" />
              <input
                id="auth-email"
                name="email"
                type="email"
                inputMode="email"
                autoComplete="email"
                required
                placeholder={t.emailPlaceholder}
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                className="w-full bg-neutral-900 border border-neutral-800 rounded-xl pl-10 pr-4 py-2.5 text-sm text-white placeholder-neutral-500 focus:outline-none focus:border-[#D2F544]"
              />
            </div>
          </div>

          <div>
            <label htmlFor="auth-password" className="block text-xs font-semibold text-neutral-300 mb-1.5">
              {t.passwordLabel}
            </label>
            <div className="relative">
              <Lock className="absolute left-3.5 top-3 w-4 h-4 text-neutral-500" />
              <input
                id="auth-password"
                name="password"
                type={showPassword ? 'text' : 'password'}
                autoComplete={isRegister ? 'new-password' : 'current-password'}
                required
                placeholder="••••••••"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="w-full bg-neutral-900 border border-neutral-800 rounded-xl pl-10 pr-11 py-2.5 text-sm text-white placeholder-neutral-500 focus:outline-none focus:border-[#D2F544]"
              />
              <button
                type="button"
                onClick={() => setShowPassword((value) => !value)}
                aria-label={showPassword ? 'Скрыть пароль' : 'Показать пароль'}
                className="absolute right-2 top-1/2 -translate-y-1/2 rounded-lg p-2 text-neutral-500 hover:text-white hover:bg-neutral-800 transition-colors"
              >
                {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
              </button>
            </div>
            {isRegister && (
              <p className="mt-1.5 text-[11px] leading-relaxed text-neutral-500">
                Минимум 8 символов, хотя бы одна буква и одна цифра.
              </p>
            )}
            {!isRegister && (
              <div className="mt-1.5 flex justify-end">
                <button
                  type="button"
                  onClick={() => {
                    onClose();
                    router.push('/auth/forgot-password');
                  }}
                  className="text-[11px] font-semibold text-neutral-400 underline-offset-2 hover:text-[#D2F544] hover:underline"
                >
                  {t.forgotPassword}
                </button>
              </div>
            )}
          </div>

          <button
            type="submit"
            disabled={isLoading}
            className="w-full mt-2 bg-[#D2F544] hover:bg-[#bce336] text-[#0C2418] font-black text-sm py-3 rounded-full transition-all shadow-md active:scale-[0.99] disabled:opacity-50 cursor-pointer"
          >
            {isLoading ? t.loading : isRegister ? t.registerBtn : t.loginBtn}
          </button>
        </form>

        {/* OAuth Social Identity Providers */}
        <div className="mt-5 space-y-3">
          <div className="relative flex items-center justify-center">
            <div className="w-full border-t border-neutral-800" />
            <span className="absolute bg-[#0E1012] px-3 text-[11px] font-bold text-neutral-500 uppercase tracking-wider">
              {t.oauthDivider}
            </span>
          </div>

          <div className="grid grid-cols-3 gap-2 pt-1">
            {/* Google */}
            <button
              type="button"
              onClick={() => handleOAuthLogin('google')}
              disabled={isLoading}
              className="flex items-center justify-center gap-2 py-2.5 px-2 rounded-xl bg-neutral-900 hover:bg-neutral-800 border border-neutral-800 hover:border-neutral-700 text-xs font-semibold text-white transition-all active:scale-95 disabled:opacity-50 cursor-pointer shadow-sm group"
              title="Войти через Google"
            >
              <svg className="w-4 h-4 shrink-0 transition-transform group-hover:scale-110" viewBox="0 0 24 24">
                <path
                  fill="#4285F4"
                  d="M23.745 12.27c0-.7-.06-1.4-.19-2.07H12v4.51h6.6c-.29 1.52-1.14 2.8-2.4 3.66v3.05h3.88c2.27-2.09 3.66-5.17 3.66-9.15z"
                />
                <path
                  fill="#34A853"
                  d="M12 24c3.24 0 5.95-1.08 7.93-2.91l-3.88-3.05c-1.08.72-2.45 1.16-4.05 1.16-3.12 0-5.77-2.1-6.72-4.93H1.25v3.15C3.26 21.36 7.36 24 12 24z"
                />
                <path
                  fill="#FBBC05"
                  d="M5.28 14.27c-.25-.72-.38-1.49-.38-2.27s.13-1.55.38-2.27V6.58H1.25C.45 8.16 0 9.97 0 12s.45 3.84 1.25 5.42l4.03-3.15z"
                />
                <path
                  fill="#EA4335"
                  d="M12 4.75c1.77 0 3.35.61 4.6 1.8l3.42-3.42C17.95 1.19 15.24 0 12 0 7.36 0 3.26 2.64 1.25 6.58l4.03 3.15c.95-2.83 3.6-4.98 6.72-4.98z"
                />
              </svg>
              <span>Google</span>
            </button>

            {/* VK ID */}
            <button
              type="button"
              onClick={() => handleOAuthLogin('vk')}
              disabled={isLoading}
              className="flex items-center justify-center gap-2 py-2.5 px-2 rounded-xl bg-neutral-900 hover:bg-neutral-800 border border-neutral-800 hover:border-neutral-700 text-xs font-semibold text-white transition-all active:scale-95 disabled:opacity-50 cursor-pointer shadow-sm group"
              title="Войти через VK ID"
            >
              <svg className="w-4 h-4 shrink-0 rounded-sm transition-transform group-hover:scale-110" viewBox="0 0 24 24" fill="none">
                <rect width="24" height="24" rx="5" fill="#0077FF" />
                <path d="M19.3 17.5h-1.8c-.7 0-.9-.5-2.1-1.8-1.1-1-1.5-1.2-1.8-1.2-.4 0-.5.1-.5.6v1.7c0 .4-.1.7-1.3.7-1.9 0-4-1.2-5.5-3.3-2.3-3.2-2.9-5.6-2.9-6.1 0-.3.1-.5.6-.5h1.8c.5 0 .6.2.8.7.9 2.6 2.4 4.9 3 4.9.2 0 .3-.1.3-.7V9.8c-.1-1.2-.7-1.3-.7-1.8 0-.2.2-.4.5-.4h2.8c.4 0 .5.2.5.7v3.6c0 .4.2.5.3.5.2 0 .4-.1.9-.6 1.3-1.5 2.3-3.7 2.3-3.7.1-.3.3-.5.8-.5h1.8c.5 0 .7.3.5.7-.2 1-2.3 3.8-2.3 3.8-.2.3-.3.5 0 .9.2.3.9.9 1.3 1.4.8 1 1.5 1.8 1.6 2.3.2.5-.1.8-.6.8z" fill="white" />
              </svg>
              <span>VK ID</span>
            </button>

            {/* Yandex ID */}
            <button
              type="button"
              onClick={() => handleOAuthLogin('yandex')}
              disabled={isLoading}
              className="flex items-center justify-center gap-2 py-2.5 px-2 rounded-xl bg-neutral-900 hover:bg-neutral-800 border border-neutral-800 hover:border-neutral-700 text-xs font-semibold text-white transition-all active:scale-95 disabled:opacity-50 cursor-pointer shadow-sm group"
              title="Войти через Яндекс ID"
            >
              <svg className="w-4 h-4 shrink-0 transition-transform group-hover:scale-110" viewBox="0 0 24 24" fill="none">
                <circle cx="12" cy="12" r="12" fill="#FC3F1D" />
                <path d="M14.5 19H12.2V13.8H10.5L8.2 19H5.7L8.6 12.8C7.1 12.3 6.2 11.1 6.2 9.5C6.2 6.8 8.1 5 11.8 5H14.5V19ZM12.2 7.1H11.5C9.7 7.1 8.6 8 8.6 9.4C8.6 10.9 9.7 11.8 11.5 11.8H12.2V7.1Z" fill="white" />
              </svg>
              <span>Яндекс</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  );
};
