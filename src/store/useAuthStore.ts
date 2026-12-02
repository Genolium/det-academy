import { create } from 'zustand';
import { api, ApiError, User } from '@/lib/api';
import { hasAuthSession, setAuthUser } from '@/lib/auth-session';
import { cacheUser, clearOfflineData, getCachedUser } from '@/lib/offline-cache';
import { clearAllResponseOutbox } from '@/lib/response-outbox';
import { clearAllAudioDrafts } from '@/lib/audioDraft';
import { useProgressStore } from '@/store/useProgressStore';
import { useErrorNotebookStore } from '@/store/useErrorNotebookStore';
import { useTestStore } from '@/store/useTestStore';

interface AuthState {
  user: User | null;
  isAuthenticated: boolean;
  isLoading: boolean;
  authChecked: boolean;
  error: string | null;
  errorCode: string | null;
  verificationEmail: string | null;
  login: (email: string, password: string) => Promise<boolean>;
  register: (email: string, password: string, name: string) => Promise<boolean>;
  oauthLogin: (params: {
    provider: 'google' | 'apple' | 'vk' | 'yandex';
    code?: string;
    redirectUri?: string;
    email?: string;
    name?: string;
    avatarUrl?: string;
    deviceId?: string;
    codeVerifier?: string;
    nonce?: string;
    state?: string;
  }) => Promise<boolean>;
  updateProfile: (params: { name?: string; avatarUrl?: string }) => Promise<boolean>;
  logout: () => Promise<void>;
  checkAuth: () => Promise<void>;
  clearError: () => void;
}

let checkAuthPromise: Promise<void> | null = null;
let authGeneration = 0;

function clearWritingDraftsFromStorage(): void {
  if (typeof window === 'undefined') return;
  try {
    const keysToRemove: string[] = [];
    for (let i = 0; i < localStorage.length; i++) {
      const k = localStorage.key(i);
      if (k && (k.startsWith('det_writing_draft:') || k === 'det_active_test_attempt_v2' || k === 'det_active_test_session_id')) {
        keysToRemove.push(k);
      }
    }
    for (const k of keysToRemove) {
      localStorage.removeItem(k);
    }
  } catch {
    // Ignore storage errors in restricted contexts.
  }
}

function resetClientSessionArtifacts(): void {
  useProgressStore.getState().resetProgressState();
  useErrorNotebookStore.getState().resetForUser();
  clearAllResponseOutbox();
  clearOfflineData({ clearPages: true });
  useTestStore.getState().startNewSession();
  clearWritingDraftsFromStorage();
  void clearAllAudioDrafts();
}

export const useAuthStore = create<AuthState>((set) => ({
  user: null,
  isAuthenticated: false,
  isLoading: false,
  authChecked: false,
  error: null,
  errorCode: null,
  verificationEmail: null,

  clearError: () => set({ error: null, errorCode: null, verificationEmail: null }),

  login: async (email, password) => {
    const gen = ++authGeneration;
    set({ isLoading: true, error: null, errorCode: null, verificationEmail: null });
    try {
      const resp = await api.login({ email, password });
      if (gen !== authGeneration) return false;
      set({ user: resp.user, isAuthenticated: true, isLoading: false, authChecked: true });
      clearOfflineData({ clearPages: true });
      cacheUser(resp.user);
      await useProgressStore.getState().syncWithBackend(resp.user.id);
      if (gen !== authGeneration) return false;
      if (resp.user?.name) {
        useProgressStore.getState().setCandidateName(resp.user.name);
      }
      return true;
    } catch (err: unknown) {
      if (gen !== authGeneration) return false;
      const msg = err instanceof Error ? err.message : 'Login failed';
      set({
        error: msg,
        errorCode: err instanceof ApiError ? err.code ?? null : null,
        isLoading: false,
      });
      return false;
    }
  },

  register: async (email, password, name) => {
    const gen = ++authGeneration;
    set({ isLoading: true, error: null, errorCode: null, verificationEmail: null });
    try {
      const resp = await api.register({ email, password, name });
      if (gen !== authGeneration) return false;
      if (resp.verificationRequired) {
        set({
          user: null,
          isAuthenticated: false,
          isLoading: false,
          verificationEmail: resp.user?.email || email.trim(),
        });
        return false;
      }
      set({ user: resp.user, isAuthenticated: true, isLoading: false, authChecked: true, verificationEmail: null });
      clearOfflineData({ clearPages: true });
      cacheUser(resp.user);
      await useProgressStore.getState().syncWithBackend(resp.user.id);
      if (gen !== authGeneration) return false;
      if (resp.user?.name) {
        useProgressStore.getState().setCandidateName(resp.user.name);
      }
      return true;
    } catch (err: unknown) {
      if (gen !== authGeneration) return false;
      const msg = err instanceof Error ? err.message : 'Registration failed';
      set({
        error: msg,
        errorCode: err instanceof ApiError ? err.code ?? null : null,
        isLoading: false,
      });
      return false;
    }
  },

  oauthLogin: async (params) => {
    const gen = ++authGeneration;
    set({ isLoading: true, error: null });
    try {
      const resp = await api.oauthLogin(params);
      if (gen !== authGeneration) return false;
      set({ user: resp.user, isAuthenticated: true, isLoading: false, authChecked: true });
      clearOfflineData({ clearPages: true });
      cacheUser(resp.user);
      await useProgressStore.getState().syncWithBackend(resp.user.id);
      if (gen !== authGeneration) return false;
      if (resp.user?.name) {
        useProgressStore.getState().setCandidateName(resp.user.name);
      }
      return true;
    } catch (err: unknown) {
      if (gen !== authGeneration) return false;
      const msg = err instanceof Error ? err.message : 'OAuth authentication failed';
      set({ error: msg, isLoading: false });
      return false;
    }
  },

  updateProfile: async (params) => {
    set({ isLoading: true, error: null });
    try {
      const updatedUser = await api.updateProfile(params);
      set({ user: updatedUser, isLoading: false });
      cacheUser(updatedUser);
      if (updatedUser?.name) {
        useProgressStore.getState().setCandidateName(updatedUser.name);
      }
      return true;
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : 'Profile update failed';
      set({ error: msg, isLoading: false });
      return false;
    }
  },

  logout: async () => {
    authGeneration++;
    set({ isLoading: true });
    // Clear scoped outbox keys while getAuthUserId() is still available before api.logout() clears it.
    clearAllResponseOutbox();
    try {
      await api.logout();
    } finally {
      resetClientSessionArtifacts();
      set({ user: null, isAuthenticated: false, isLoading: false, authChecked: true, error: null, errorCode: null });
    }
  },

  checkAuth: async () => {
    if (typeof window === 'undefined') return;
    if (checkAuthPromise) return checkAuthPromise;
    const gen = authGeneration;
    checkAuthPromise = (async () => {
      if (typeof window === 'undefined') return;
      if (!hasAuthSession()) {
        if (gen !== authGeneration) return;
        // No local access token: do not probe /auth/me and /auth/refresh just
        // to render a 401 in the console for every anonymous visitor.
        useProgressStore.getState().resetProgressState();
        useErrorNotebookStore.getState().resetForUser();
        set({ user: null, isAuthenticated: false, isLoading: false, authChecked: true });
        return;
      }

      set({ isLoading: true });
      try {
        const user = await api.getMe();
        if (gen !== authGeneration) return;
        setAuthUser(user.id);
        set({ user, isAuthenticated: true, isLoading: false, authChecked: true });
        cacheUser(user);
        if (user?.name) {
          useProgressStore.getState().setCandidateName(user.name);
        }
        useProgressStore.getState().syncWithBackend(user.id);
      } catch (err) {
        if (gen !== authGeneration) return;
        if (err instanceof ApiError && err.status === 401) {
          // authFetch already attempted a single-flight refresh once on 401.
          clearAllResponseOutbox();
          await api.logout().catch(() => {});
          if (gen !== authGeneration) return;
          resetClientSessionArtifacts();
          set({ user: null, isAuthenticated: false, isLoading: false, authChecked: true });
          return;
        }
        // A network/5xx failure must not destroy the local session token. If a
        // recent profile snapshot exists, keep the authenticated UI usable in
        // offline mode; 401 failures above deliberately skip this path.
        const cached = getCachedUser();
        if (cached) {
          set({ user: cached, isAuthenticated: true, isLoading: false, authChecked: true });
          return;
        }
        set({ user: null, isAuthenticated: false, isLoading: false, authChecked: true });
      }
    })();
    try {
      await checkAuthPromise;
    } finally {
      checkAuthPromise = null;
    }
  },
}));
