'use client';

import React, { useCallback, useEffect, useState } from 'react';
import { useRouter } from 'next/navigation';
import { ActiveDeviceSession, api } from '@/lib/api';
import { useAuthStore } from '@/store/useAuthStore';
import { useSettingsStore } from '@/store/useSettingsStore';
import { Download, Laptop, Loader2, ShieldAlert, Trash2 } from 'lucide-react';

function summarizeUserAgent(ua: string, ru: boolean): string {
  if (!ua) return ru ? 'Неизвестное устройство' : 'Unknown device';
  const browser = ua.includes('Edg/')
    ? 'Edge'
    : ua.includes('Chrome/')
    ? 'Chrome'
    : ua.includes('Firefox/')
    ? 'Firefox'
    : ua.includes('Safari/')
    ? 'Safari'
    : 'Browser';
  const os = ua.includes('iPhone') || ua.includes('iPad')
    ? 'iOS'
    : ua.includes('Android')
    ? 'Android'
    : ua.includes('Mac OS X')
    ? 'macOS'
    : ua.includes('Windows')
    ? 'Windows'
    : ua.includes('Linux')
    ? 'Linux'
    : 'Desktop';
  return `${browser} · ${os}`;
}

export const PrivacyCenterCard: React.FC = () => {
  const router = useRouter();
  const locale = useSettingsStore((state) => state.locale);
  const { logout } = useAuthStore();
  const ru = locale === 'ru';

  const [sessions, setSessions] = useState<ActiveDeviceSession[]>([]);
  const [loadingSessions, setLoadingSessions] = useState(true);
  const [revokingId, setRevokingId] = useState<string | null>(null);
  const [exporting, setExporting] = useState(false);
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false);
  const [deletePhrase, setDeletePhrase] = useState('');
  const [deleting, setDeleting] = useState(false);
  const [feedback, setFeedback] = useState<string | null>(null);

  const loadSessions = useCallback(async () => {
    setLoadingSessions(true);
    try {
      const res = await api.getActiveSessions();
      setSessions(res.sessions || []);
    } catch {
      setSessions([]);
    } finally {
      setLoadingSessions(false);
    }
  }, []);

  useEffect(() => {
    void loadSessions();
  }, [loadSessions]);

  const handleRevoke = async (id: string) => {
    setRevokingId(id);
    setFeedback(null);
    try {
      await api.revokeActiveSession(id);
      setSessions((prev) => prev.filter((s) => s.id !== id));
    } catch {
      setFeedback(ru ? 'Не удалось завершить сеанс' : 'Could not revoke session');
    } finally {
      setRevokingId(null);
    }
  };

  const handleExport = async () => {
    setExporting(true);
    setFeedback(null);
    try {
      const payload = await api.exportMyData();
      const blob = new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = 'det-academy-data-export.json';
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
      setFeedback(ru ? 'Архив данных сформирован и скачан.' : 'Data export downloaded.');
    } catch {
      setFeedback(ru ? 'Ошибка экспорта данных.' : 'Failed to export data.');
    } finally {
      setExporting(false);
    }
  };

  const handleDeleteAccount = async () => {
    if (deletePhrase.trim().toUpperCase() !== 'DELETE') return;
    setDeleting(true);
    setFeedback(null);
    try {
      await api.deleteMyAccount();
      await logout();
      router.push('/');
    } catch {
      setFeedback(ru ? 'Не удалось удалить аккаунт.' : 'Failed to delete account.');
      setDeleting(false);
    }
  };

  return (
    <div className="bg-[#0E1012] border border-neutral-800 rounded-3xl p-6 text-white space-y-6" data-testid="privacy-center-card">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 border-b border-neutral-800 pb-4">
        <div>
          <h2 className="text-sm font-bold text-white">
            {ru ? 'Центр приватности и сеансов' : 'Privacy & Active Sessions Center'}
          </h2>
          <p className="text-xs text-neutral-400 mt-0.5">
            {ru
              ? 'Управляйте активными устройствами, скачайте полную копию своих данных или полностью удалите аккаунт.'
              : 'Manage active device sessions, download a JSON copy of your records, or permanently delete your account.'}
          </p>
        </div>

        <button
          type="button"
          onClick={() => void handleExport()}
          disabled={exporting}
          className="inline-flex items-center gap-2 rounded-xl bg-neutral-900 hover:bg-neutral-800 border border-neutral-700 px-3.5 py-2 text-xs font-bold text-[#D2F544] disabled:opacity-50 cursor-pointer shrink-0"
        >
          {exporting ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Download className="w-3.5 h-3.5" />}
          <span>{ru ? 'Скачать мои данные (JSON)' : 'Export my data (JSON)'}</span>
        </button>
      </div>

      {feedback && (
        <div className="rounded-xl border border-neutral-700 bg-neutral-900 px-3 py-2 text-xs text-neutral-200">
          {feedback}
        </div>
      )}

      {/* Active Sessions */}
      <div className="space-y-3">
        <h3 className="text-xs font-bold uppercase tracking-wider text-neutral-400">
          {ru ? 'Активные устройства и сеансы' : 'Active Devices & Sessions'}
        </h3>
        {loadingSessions ? (
          <div className="text-xs text-neutral-500 flex items-center gap-2">
            <Loader2 className="w-3.5 h-3.5 animate-spin" />
            <span>{ru ? 'Загрузка…' : 'Loading…'}</span>
          </div>
        ) : sessions.length === 0 ? (
          <p className="text-xs text-neutral-500">
            {ru ? 'Нет активных долгоживущих refresh-сеансов.' : 'No active refresh sessions recorded.'}
          </p>
        ) : (
          <div className="space-y-2">
            {sessions.map((sess) => (
              <div
                key={sess.id}
                className="flex flex-col sm:flex-row sm:items-center justify-between gap-2 rounded-2xl border border-neutral-800 bg-neutral-900/60 px-4 py-3 text-xs"
              >
                <div className="flex items-center gap-3 min-w-0">
                  <Laptop className="w-4 h-4 text-[#D2F544] shrink-0" />
                  <div className="min-w-0">
                    <div className="font-bold text-white flex items-center gap-2 flex-wrap">
                      <span>{summarizeUserAgent(sess.userAgent, ru)}</span>
                      {sess.isCurrent && (
                        <span className="rounded-full bg-[#D2F544]/20 text-[#D2F544] px-2 py-0.5 text-[10px]">
                          {ru ? 'Текущий' : 'Current'}
                        </span>
                      )}
                    </div>
                    <p className="text-[11px] text-neutral-400">
                      {sess.ipPrefix ? `${sess.ipPrefix} · ` : ''}
                      {new Date(sess.createdAt).toLocaleDateString(ru ? 'ru-RU' : 'en-US')}
                    </p>
                  </div>
                </div>
                {!sess.isCurrent && (
                  <button
                    type="button"
                    disabled={revokingId === sess.id}
                    onClick={() => void handleRevoke(sess.id)}
                    className="rounded-xl border border-neutral-700 hover:border-red-700 hover:bg-red-950/40 px-3 py-1.5 text-[11px] font-bold text-neutral-300 hover:text-red-300 cursor-pointer self-start sm:self-auto"
                  >
                    {revokingId === sess.id ? '…' : ru ? 'Завершить' : 'Revoke'}
                  </button>
                )}
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Danger Zone: Delete Account */}
      <div className="border-t border-neutral-800 pt-4">
        {!confirmDeleteOpen ? (
          <button
            type="button"
            onClick={() => setConfirmDeleteOpen(true)}
            className="inline-flex items-center gap-2 text-xs font-bold text-rose-400 hover:text-rose-300 cursor-pointer"
          >
            <Trash2 className="w-3.5 h-3.5" />
            <span>{ru ? 'Удалить аккаунт и все данные' : 'Delete my account & all data'}</span>
          </button>
        ) : (
          <div className="rounded-2xl border border-rose-900/60 bg-rose-950/20 p-4 space-y-3">
            <div className="flex items-center gap-2 text-xs font-bold text-rose-300">
              <ShieldAlert className="w-4 h-4" />
              <span>
                {ru
                  ? 'Необратимое удаление: введите DELETE для подтверждения.'
                  : 'Permanent action: type DELETE to confirm.'}
              </span>
            </div>
            <div className="flex flex-col sm:flex-row gap-2">
              <input
                type="text"
                value={deletePhrase}
                onChange={(e) => setDeletePhrase(e.target.value)}
                placeholder="DELETE"
                className="rounded-xl bg-neutral-950 border border-rose-900/60 px-3 py-2 text-xs text-white focus:outline-none focus:border-rose-500"
              />
              <button
                type="button"
                disabled={deletePhrase.trim().toUpperCase() !== 'DELETE' || deleting}
                onClick={() => void handleDeleteAccount()}
                className="rounded-xl bg-rose-600 hover:bg-rose-500 disabled:opacity-40 px-4 py-2 text-xs font-black text-white cursor-pointer"
              >
                {deleting ? '…' : ru ? 'Удалить навсегда' : 'Permanently delete'}
              </button>
              <button
                type="button"
                onClick={() => {
                  setConfirmDeleteOpen(false);
                  setDeletePhrase('');
                }}
                className="rounded-xl border border-neutral-700 px-3 py-2 text-xs text-neutral-300 hover:text-white cursor-pointer"
              >
                {ru ? 'Отмена' : 'Cancel'}
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
};
