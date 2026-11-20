'use client';

import React from 'react';
import Link from 'next/link';
import { useSettingsStore } from '@/store/useSettingsStore';
import { PillBadge } from '@/components/ui/PillBadge';
import { ShieldCheck, Sliders, Scale, GraduationCap, ArrowLeft } from 'lucide-react';

export default function MethodologyPage() {
  const locale = useSettingsStore((state) => state.locale);
  const ru = locale === 'ru';

  return (
    <div className="min-h-screen py-12 px-4 sm:px-6 ambient-glow">
      <div className="max-w-4xl mx-auto space-y-8">
        <div className="space-y-3">
          <Link
            href="/"
            className="inline-flex items-center gap-1.5 text-xs font-bold text-neutral-600 hover:text-[#0E1012]"
          >
            <ArrowLeft className="w-3.5 h-3.5" />
            <span>{ru ? 'На главную' : 'Back home'}</span>
          </Link>
          <div>
            <PillBadge variant="mint" prefixHash>
              {ru ? 'Прозрачность и психометрика' : 'Psychometrics & Transparency'}
            </PillBadge>
          </div>
          <h1 className="text-3xl sm:text-5xl font-black tracking-tight text-[#0E1012]">
            {ru ? 'Методика оценки DET Academy' : 'DET Academy Assessment Methodology'}
          </h1>
          <p className="text-sm sm:text-base text-neutral-600 leading-relaxed max-w-3xl">
            {ru
              ? 'DET Academy не выдаёт себя за официальный центр Duolingo English Test. Эта страница подробно описывает, как устроены адаптивный подбор заданий, расчёт диапазона баллов, экспертная калибровка Speaking/Writing и проверка требований университетов.'
              : 'DET Academy is an independent preparation platform and never represents official Duolingo English Test certification. Here is exactly how adaptive item selection, score confidence ranges, productive rubric calibration, and university thresholds work.'}
          </p>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-5">
          <section className="rounded-3xl border border-neutral-200 bg-white/90 p-6 space-y-3 shadow-sm">
            <div className="flex items-center gap-2 text-[#0C2418] font-black text-base">
              <Sliders className="w-5 h-5 text-emerald-700" />
              <h2>{ru ? '1. Адаптивная модель 2PL IRT и EAP' : '1. 2PL IRT & EAP Estimation'}</h2>
            </div>
            <p className="text-xs sm:text-sm text-neutral-700 leading-relaxed">
              {ru
                ? 'Уровень владения θ ∈ [-3.0, +3.0] оценивается на сервере байесовским методом EAP (Expected A Posteriori) по всем проверенным ответам с учётом сложности (b) и дискриминации (a) каждого задания. Новые задания выбираются по максимуму информации Фишера (MFI) с контролем экспозиции.'
                : 'Latent ability θ ∈ [-3.0, +3.0] is estimated server-side via Expected A Posteriori (EAP) quadrature using per-item difficulty (b) and discrimination (a). Subsequent items maximize 2PL Fisher Information while excluding recently seen prompts.'}
            </p>
          </section>

          <section className="rounded-3xl border border-neutral-200 bg-white/90 p-6 space-y-3 shadow-sm">
            <div className="flex items-center gap-2 text-[#0C2418] font-black text-base">
              <Scale className="w-5 h-5 text-emerald-700" />
              <h2>{ru ? '2. Шкала 10–160 и статус NOT_MEASURED' : '2. 10–160 Scale & Honest Unmeasured States'}</h2>
            </div>
            <p className="text-xs sm:text-sm text-neutral-700 leading-relaxed">
              {ru
                ? 'Пропущенные разделы, обрывы загрузки или сбои внешнего AI-оценщика никогда не превращаются в выдуманный балл. Если навык не измерен объективно, отчёт и аналитика явно показывают NOT_MEASURED, а сертификат выдаётся только при покрытии ≥ 90% этапов без тайм-аутов.'
                : 'Skipped sections or failed external AI evaluations never turn into fabricated scores. Unmeasured skills remain explicitly NOT_MEASURED, and internal certificates require >= 90% scored item coverage without timeout penalties.'}
            </p>
          </section>

          <section className="rounded-3xl border border-neutral-200 bg-white/90 p-6 space-y-3 shadow-sm">
            <div className="flex items-center gap-2 text-[#0C2418] font-black text-base">
              <ShieldCheck className="w-5 h-5 text-emerald-700" />
              <h2>{ru ? '3. Двойная калибровка Speaking & Writing' : '3. Dual Speaking & Writing Calibration'}</h2>
            </div>
            <p className="text-xs sm:text-sm text-neutral-700 leading-relaxed">
              {ru
                ? 'Обезличенные ответы пользователей с явным согласием размечаются двумя независимыми экспертами по шкале 0–5. Портал калибровки рассчитывает Quadratic Weighted Kappa (QWK), Pearson r, MAE и сдвиг (drift) отдельно по Speaking, Writing и версиям моделей.'
                : 'Opt-in de-identified responses are blindly scored 0–5 by independent human raters. The calibration portal tracks Quadratic Weighted Kappa (QWK), Pearson r, MAE, and model bias separately across Speaking, Writing, and evaluator versions.'}
            </p>
          </section>

          <section className="rounded-3xl border border-neutral-200 bg-white/90 p-6 space-y-3 shadow-sm">
            <div className="flex items-center gap-2 text-[#0C2418] font-black text-base">
              <GraduationCap className="w-5 h-5 text-emerald-700" />
              <h2>{ru ? '4. Пороги вузов: Reach / Target / Safety' : '4. Verified University Tiers'}</h2>
            </div>
            <p className="text-xs sm:text-sm text-neutral-700 leading-relaxed">
              {ru
                ? 'Личный шортлист сравнивает подтверждённый проходной балл университета с вашим доверительным интервалом estimatedRange: Safety (нижняя граница выше порога), Target (порог в диапазоне прогноза), Reach (нужен рост). Если официальный порог не подтверждён источником и датой, он помечается как «не подтверждён».'
                : 'Your shortlist compares verified university minimums against your confidence interval (estimatedRange): Safety (lower bound meets threshold), Target (threshold sits inside interval), Reach (above upper bound). Thresholds lacking source provenance remain explicitly unverified.'}
            </p>
          </section>
        </div>

        <div className="rounded-3xl border border-neutral-800 bg-[#0E1012] p-6 text-xs text-neutral-300 leading-relaxed">
          <strong className="text-[#D2F544] block mb-1">
            {ru ? 'Важное ограничение' : 'Important boundary'}
          </strong>
          {ru
            ? 'Прогнозы DET Academy отражают академическую готовность на тренировочных заданиях DET Academy и не гарантируют конкретный балл официального Duolingo English Test. Окончательные требования приёма всегда уточняйте на официальной странице приёмной комиссии выбранного вуза.'
            : 'DET Academy estimates measure readiness on DET Academy practice items and do not guarantee a specific official Duolingo English Test score. Always confirm final admissions requirements on each university official website.'}
        </div>
      </div>
    </div>
  );
}
