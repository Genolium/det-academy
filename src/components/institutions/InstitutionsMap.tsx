'use client';

import React, { useEffect, useMemo, useRef, useState } from 'react';
import 'leaflet/dist/leaflet.css';
import { Institution, api } from '@/lib/api';
import { directusCms } from '@/lib/directus';
import { PillBadge } from '@/components/ui/PillBadge';
import { Search, MapPin, Globe, ExternalLink, Filter, GraduationCap, CheckCircle2, ArrowRight } from 'lucide-react';
import Link from 'next/link';
import { useSettingsStore } from '@/store/useSettingsStore';
import { localizeCountry } from '@/lib/countryNames';
import { translations } from '@/lib/translations';

function escapeHtml(value: unknown): string {
  return String(value ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

interface CatalogStats {
  total: number;
  official: number;
  extended: number;
  countries: number;
  withCity: number;
  withScore: number;
  categories: Record<string, number>;
}

function formatLocation(
  inst: { city?: string; state?: string; country?: string },
  locale: 'ru' | 'en'
): string {
  const parts = [inst.city, inst.state].filter(Boolean);
  return parts.length ? parts.join(', ') : localizeCountry(inst.country, locale);
}

function safeExternalUrl(value?: string): string {
  if (!value) return '#';
  try {
    const parsed = new URL(value, window.location.origin);
    return parsed.protocol === 'http:' || parsed.protocol === 'https:' ? parsed.toString() : '#';
  } catch {
    return '#';
  }
}

export const InstitutionsMap: React.FC = () => {
  const { locale } = useSettingsStore();
  const localeRef = useRef(locale);
  useEffect(() => {
    localeRef.current = locale;
  }, [locale]);
  const t = translations[locale].institutions;
  const [institutions, setInstitutions] = useState<Institution[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [catalogStats, setCatalogStats] = useState<CatalogStats | null>(null);

  // Filters
  const [search, setSearch] = useState('');
  const [selectedCountry, setSelectedCountry] = useState('All');
  const [selectedCategory, setSelectedCategory] = useState('All');

  // Selected item to center map
  const [selectedInstitution, setSelectedInstitution] = useState<Institution | null>(null);

  const mapContainerRef = useRef<HTMLDivElement>(null);
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const mapInstanceRef = useRef<any>(null);
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const markersRef = useRef<any[]>([]);
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const leafletRef = useRef<any>(null);

  // 1. Fetch institutions: merge comprehensive dataset with Directus & Go backend
  useEffect(() => {
    const fetchData = async () => {
      setLoading(true);
      setLoadError(null);
      try {
        const baseMap = new Map<string, Institution>();
        const keyFor = (item: Institution) => `${item.name.toLowerCase().trim()}|${item.country.toLowerCase().trim()}`;
        let loaded = 0;

        // The full catalogue is served by a server route so the 12k+ records
        // never enter the JavaScript bundle.
        let catalog: { institutions?: Institution[]; stats?: CatalogStats } | null = null;
        for (let attempt = 0; attempt < 3 && !catalog; attempt += 1) {
          try {
            const catalogResponse = await fetch('/registry/institutions-map', { cache: 'force-cache' });
            if (!catalogResponse.ok) throw new Error(`catalog ${catalogResponse.status}`);
            catalog = await catalogResponse.json();
          } catch {
            if (attempt < 2) await new Promise((resolve) => setTimeout(resolve, 400));
          }
        }
        if (catalog && Array.isArray(catalog.institutions)) {
          catalog.institutions.forEach((item: Institution) => {
            baseMap.set(keyFor(item), item);
            loaded++;
          });
          setCatalogStats(catalog.stats || null);
        }

        // Keep admin/Directus-added institutions visible even if they are not
        // in the static catalogue.
        if (loaded === 0) {
          const res = await api.getInstitutions();
          if (res && res.institutions) {
            res.institutions.forEach((item) => {
              baseMap.set(keyFor(item), { ...item, source: item.source || 'extended', verified: Boolean(item.verified) });
              loaded++;
            });
          }
        }

        if (loaded === 0) {
          setLoadError(
            locale === 'ru'
              ? (locale === 'ru' ? 'Каталог вузов временно недоступен. Данные не подменяются локальной копией.' : 'The university catalogue is temporarily unavailable. Data is not replaced with a local copy.')
              : 'The institution catalogue is temporarily unavailable. No local fallback is shown.'
          );
        } else {
          // Render the verified catalogue immediately. The CMS merge below is
          // an enrichment and must never delay the map.
          setInstitutions(Array.from(baseMap.values()));
        }

        // Merge from Directus CMS
        try {
          const directusData = await directusCms.getInstitutions();
          if (directusData && directusData.length > 0) {
            directusData.forEach((d) => {
              baseMap.set(`${d.name.toLowerCase().trim()}|${d.country.toLowerCase().trim()}`, {
                id: d.id,
                name: d.name,
                country: d.country,
                city: d.city,
                state: d.state,
                minScore: d.min_score,
                subscoreReqs: d.subscore_reqs,
                latitude: d.latitude,
                longitude: d.longitude,
                websiteUrl: d.website_url,
                logoUrl: d.logo_url,
                category: d.category || 'Top Global',
                acceptanceRate: d.acceptance_rate,
                programs: d.programs || [],
                createdAt: new Date().toISOString(),
                source: 'extended',
                verified: false,
              });
            });
            setInstitutions(Array.from(baseMap.values()));
          }
        } catch {}
      } catch {
        setLoadError(locale === 'ru' ? 'Не удалось загрузить каталог вузов. Проверьте соединение и обновите страницу.' : 'Could not load the university catalogue. Check your connection and refresh the page.');
      } finally {
        setLoading(false);
      }
    };
    fetchData();
  }, []);

  // 2. Synchronous Filter Logic (useMemo guarantees 0 lag and eliminates ghost cards in sidebar)
  const filteredInstitutions = useMemo(() => {
    let result = institutions;

    if (search.trim() !== '') {
      const q = search.toLowerCase();
      result = result.filter(
        (inst) =>
          inst.name.toLowerCase().includes(q) ||
          (inst.city || '').toLowerCase().includes(q) ||
          (inst.state || '').toLowerCase().includes(q) ||
          inst.country.toLowerCase().includes(q)
      );
    }

    if (selectedCountry !== 'All') {
      result = result.filter((inst) => inst.country === selectedCountry);
    }

    if (selectedCategory !== 'All') {
      result = result.filter((inst) => inst.category === selectedCategory);
    }

    return result;
  }, [search, selectedCountry, selectedCategory, institutions]);

  // 3. Initialize Leaflet Map safely in client
  useEffect(() => {
    if (typeof window === 'undefined' || !mapContainerRef.current) return;

    // Load leaflet css dynamically if not already loaded
    let isSubscribed = true;

    // Dynamically import Leaflet once and cache module reference
    import('leaflet').then((L) => {
      if (!isSubscribed || !mapContainerRef.current) return;
      leafletRef.current = L;

      // Clean existing map instance if any
      if (mapInstanceRef.current) {
        mapInstanceRef.current.remove();
        mapInstanceRef.current = null;
      }

      // Initialize map centered at global view with attribution disabled for clean UI
      const map = L.map(mapContainerRef.current, {
        center: [38.0, -20.0],
        zoom: 3,
        minZoom: 2,
        maxZoom: 18,
        scrollWheelZoom: false,
      });

      L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
        attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors',
        maxZoom: 19,
      }).addTo(map);

      mapInstanceRef.current = map;

      // Dynamic clustering on pan and zoom
      const onMapMove = () => {
        // updateMarkers only closes over stable state setters and refs.
        // eslint-disable-next-line react-hooks/immutability
        updateMarkers(L, map, filteredInstitutionsRef.current);
      };
      map.on('zoomend', onMapMove);
      map.on('moveend', onMapMove);

      // eslint-disable-next-line react-hooks/immutability
      updateMarkers(L, map, filteredInstitutions);
    });

    return () => {
      isSubscribed = false;
      if (mapInstanceRef.current) {
        mapInstanceRef.current.remove();
        mapInstanceRef.current = null;
      }
    };
  }, []);

  const filteredInstitutionsRef = useRef<Institution[]>(filteredInstitutions);
  useEffect(() => {
    // The map event handlers need the latest filters without recreating the Leaflet map.
    // eslint-disable-next-line react-hooks/immutability
    filteredInstitutionsRef.current = filteredInstitutions;
  }, [filteredInstitutions]);

  // 4. Debounced marker update reusing cached Leaflet module reference
  useEffect(() => {
    if (!mapInstanceRef.current || typeof window === 'undefined') return;
    const timer = setTimeout(() => {
      const render = (L: unknown) => {
        if (!mapInstanceRef.current) return;
        // eslint-disable-next-line react-hooks/immutability
        updateMarkers(L, mapInstanceRef.current, filteredInstitutions);
      };
      if (leafletRef.current) {
        render(leafletRef.current);
      } else {
        void import('leaflet').then((L) => {
          leafletRef.current = L;
          render(L);
        });
      }
    }, 200);
    return () => clearTimeout(timer);
  }, [filteredInstitutions]);

  // Helper to render individual university badge marker
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  function renderSingleMarker(L: any, map: any, inst: Institution) {
    if (!inst.latitude || !inst.longitude) return;

    // Color based on score
    const badgeBg = inst.minScore >= 125 ? '#0C2418' : inst.minScore >= 120 ? '#111315' : '#1e293b';
    const badgeText = '#D2F544';

    const customIcon = L.divIcon({
      className: 'custom-det-marker',
      html: `
        <div style="
          background: ${badgeBg};
          color: ${badgeText};
          border: 2px solid #D2F544;
          border-radius: 9999px;
          padding: 3px 8px;
          font-size: 11px;
          font-weight: 800;
          box-shadow: 0 4px 12px rgba(0,0,0,0.3);
          display: flex;
          align-items: center;
          gap: 4px;
          white-space: nowrap;
          cursor: pointer;
          transform: translate(-50%, -50%);
        ">
          <span>${inst.minScore > 0 ? inst.minScore : 'DET'}</span>
        </div>
      `,
      iconSize: [40, 24],
      iconAnchor: [20, 12],
    });

    const marker = L.marker([inst.latitude, inst.longitude], { icon: customIcon });

    const activeLocale = localeRef.current;
    const popupContent = `
      <div style="font-family: inherit; padding: 4px; max-width: 240px;">
        <div style="font-size: 10px; font-weight: 700; text-transform: uppercase; color: #16a34a; margin-bottom: 2px;">
          ${escapeHtml(inst.category)} • ${escapeHtml(localizeCountry(inst.country, activeLocale))}
        </div>
        <div style="font-size: 14px; font-weight: 800; color: #0f172a; margin-bottom: 4px; line-height: 1.2;">
          ${escapeHtml(inst.name)}
        </div>
        <div style="font-size: 11px; color: #64748b; margin-bottom: 8px;">
          📍 ${escapeHtml(formatLocation(inst, activeLocale))}
        </div>
        <div style="background: #f1f5f9; padding: 6px 8px; border-radius: 8px; font-size: 11px; margin-bottom: 8px;">
          ${inst.minScore > 0 ? `<strong>${activeLocale === 'ru' ? 'Минимальный балл DET (ориентир)' : 'DET score (platform reference)'}:</strong> <span style="color: #047857; font-weight: 800;">${inst.minScore}+</span>` : `<strong>${activeLocale === 'ru' ? 'Минимальный балл DET' : 'DET score'}:</strong> <span style="color: #475569;">${activeLocale === 'ru' ? 'не подтверждён' : 'not confirmed'}</span>`}
          ${inst.subscoreReqs && activeLocale === 'ru' ? `<div style="font-size: 10px; color: #475569; margin-top: 2px;">${escapeHtml(inst.subscoreReqs)}</div>` : ''}
        </div>
        <a href="${safeExternalUrl(inst.websiteUrl)}" target="_blank" rel="noopener noreferrer" style="
          display: inline-block;
          background: #0f172a;
          color: #D2F544;
          font-size: 11px;
          font-weight: 700;
          padding: 5px 10px;
          border-radius: 9999px;
          text-decoration: none;
        ">
          ${locale === 'ru' ? 'Сайт приёмной комиссии' : 'Admissions website'} ↗
        </a>
      </div>
    `;

    marker.bindPopup(popupContent);
    marker.on('click', () => {
      setSelectedInstitution(inst);
    });

    marker.addTo(map);
    markersRef.current.push(marker);
  }

  // Helper to draw markers: clusters into blobs at macro scale, unfolds into individual unis when zoomed in
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  function updateMarkers(L: any, map: any, list: Institution[]) {
    // Clear old markers
    markersRef.current.forEach((m) => m.remove());
    markersRef.current = [];

    if (!map || list.length === 0) return;

    const zoom = map.getZoom();
    const bounds = map.getBounds().pad(0.25);

    // Filter to current viewport
    const visible = list.filter(
      (inst) => inst.latitude && inst.longitude && bounds.contains([inst.latitude, inst.longitude])
    );

    // Macro zoom (< 10): Cluster into sleek brand blobs
    if (zoom < 10) {
      const clusterRadius = zoom <= 4 ? 80 : zoom <= 6 ? 65 : 50; // pixels
      const clusters: Record<string, { institutions: Institution[]; sumLat: number; sumLng: number }> = {};

      visible.forEach((inst) => {
        const p = map.project([inst.latitude, inst.longitude], zoom);
        const cellX = Math.floor(p.x / clusterRadius);
        const cellY = Math.floor(p.y / clusterRadius);
        const key = `${cellX}_${cellY}`;

        if (!clusters[key]) {
          clusters[key] = {
            institutions: [],
            sumLat: 0,
            sumLng: 0,
          };
        }
        clusters[key].institutions.push(inst);
        clusters[key].sumLat += inst.latitude;
        clusters[key].sumLng += inst.longitude;
      });

      Object.values(clusters).forEach((cluster) => {
        const count = cluster.institutions.length;
        if (count === 1) {
          renderSingleMarker(L, map, cluster.institutions[0]);
        } else {
          const centerLat = cluster.sumLat / count;
          const centerLng = cluster.sumLng / count;
          const blobSize = count >= 100 ? 52 : count >= 20 ? 44 : 36;

          const clusterIcon = L.divIcon({
            className: 'custom-det-cluster-blob',
            html: `
              <div style="
                width: ${blobSize}px;
                height: ${blobSize}px;
                background: linear-gradient(135deg, #0C2418 0%, #153e2a 100%);
                border: 2px solid #D2F544;
                border-radius: 9999px;
                color: #D2F544;
                font-family: inherit;
                box-shadow: 0 4px 14px rgba(0,0,0,0.4), 0 0 10px rgba(210, 245, 68, 0.25);
                display: flex;
                flex-direction: column;
                align-items: center;
                justify-content: center;
                cursor: pointer;
                user-select: none;
                transform: translate(-50%, -50%);
              ">
                <span style="font-size: ${count >= 100 ? '12px' : '11px'}; font-weight: 900; line-height: 1;">${count}</span>
                <span style="font-size: 8px; font-weight: 700; text-transform: uppercase; opacity: 0.85; line-height: 1; margin-top: 1px;">${locale === 'ru' ? 'вузов' : 'institutions'}</span>
              </div>
            `,
            iconSize: [blobSize, blobSize],
            iconAnchor: [blobSize / 2, blobSize / 2],
          });

          const marker = L.marker([centerLat, centerLng], { icon: clusterIcon }).addTo(map);

          marker.on('click', () => {
            const lats = cluster.institutions.map((i) => i.latitude);
            const lngs = cluster.institutions.map((i) => i.longitude);
            const minLat = Math.min(...lats);
            const maxLat = Math.max(...lats);
            const minLng = Math.min(...lngs);
            const maxLng = Math.max(...lngs);

            if (Math.abs(minLat - maxLat) < 0.005 && Math.abs(minLng - maxLng) < 0.005) {
              map.setView([centerLat, centerLng], Math.min(map.getZoom() + 3, 13), { animate: true });
            } else {
              const b = L.latLngBounds([minLat, minLng], [maxLat, maxLng]);
              map.fitBounds(b.pad(0.3), { animate: true, maxZoom: 13 });
            }
          });

          markersRef.current.push(marker);
        }
      });
      return;
    }

    // Micro zoom (zoom >= 10): Render individual university markers directly
    visible.slice(0, 400).forEach((inst) => {
      renderSingleMarker(L, map, inst);
    });
  }

  const handleFocusInstitution = (inst: Institution) => {
    setSelectedInstitution(inst);
    if (mapInstanceRef.current && inst.latitude && inst.longitude) {
      mapInstanceRef.current.flyTo([inst.latitude, inst.longitude], 11, {
        duration: 1.2,
      });
      // Find marker and open popup
      const marker = markersRef.current.find((m) => {
        const latLng = m.getLatLng();
        return Math.abs(latLng.lat - inst.latitude) < 0.001 && Math.abs(latLng.lng - inst.longitude) < 0.001;
      });
      if (marker) {
        marker.openPopup();
      }
    }
  };

  // Dynamically compute list of countries and categories from dataset
  const countries = React.useMemo(() => {
    const set = new Set<string>();
    institutions.forEach((i) => {
      if (i.country) set.add(i.country);
    });
    // Top destination countries first, then alphabetical
    const priority = [
      'United States',
      'United Kingdom',
      'Canada',
      'Germany',
      'France',
      'Australia',
      'Japan',
      'China',
      'India',
      'Korea, Republic of',
      'Spain',
      'Italy',
      'Switzerland',
      'Singapore',
      'Netherlands',
      'Ireland',
    ];
    const rest = Array.from(set).filter((c) => !priority.includes(c)).sort();
    return ['All', ...priority.filter((p) => set.has(p)), ...rest];
  }, [institutions]);

  const categories = useMemo(() => {
    const preferred = [
      'Ivy League',
      'Top Global',
      'Top STEM',
      'Public Research',
      'Private Research',
      'Public University',
      'National University',
      'Liberal Arts',
      'Community College',
      'Official DET',
    ];
    const available = new Set(catalogStats ? Object.keys(catalogStats.categories) : []);
    return ['All', ...preferred.filter((item) => available.has(item)), ...Array.from(available).filter((item) => !preferred.includes(item)).sort()];
  }, [catalogStats]);

  return (
    <div className="space-y-8">
      {loadError && (
        <div className="rounded-2xl border border-amber-300 bg-amber-50 p-4 text-xs text-amber-800">
          {loadError}
        </div>
      )}

      {/* Search and Filters Bar */}
      <div className="bg-white p-6 rounded-3xl border border-neutral-200 shadow-sm space-y-4">
        <div className="grid grid-cols-1 md:grid-cols-12 gap-4 items-center">
          {/* Search box */}
          <div className="md:col-span-8 relative">
            <Search className="w-4 h-4 text-neutral-400 absolute left-4 top-3.5" />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t.searchPlaceholder}
              className="w-full bg-neutral-50 border border-neutral-200 focus:border-[#0E1012] rounded-2xl pl-11 pr-4 py-3 text-sm text-neutral-900 outline-none font-medium placeholder-neutral-400"
            />
          </div>

          {/* Country filter */}
          <div className="md:col-span-4">
            <select
              aria-label={locale === 'ru' ? 'Страна' : 'Country'}
              value={selectedCountry}
              onChange={(e) => setSelectedCountry(e.target.value)}
              className="w-full bg-neutral-50 border border-neutral-200 rounded-2xl px-3 py-3 text-xs sm:text-sm font-medium text-neutral-800 outline-none cursor-pointer"
            >
              {countries.map((c) => (
                <option key={c} value={c}>
                  {c === 'All' ? t.allCountries : localizeCountry(c, locale)}
                </option>
              ))}
            </select>
          </div>

        </div>

        {catalogStats && (
          <p className="text-[11px] text-neutral-500 leading-relaxed">
            {locale === 'ru'
              ? `На карте ${catalogStats.total.toLocaleString('ru-RU')} официальных вузов Duolingo в ${catalogStats.countries} странах. Координаты и города подтверждены по Wikipedia/Wikidata. Пороги DET и категории — ориентировочные данные каталога: проверяйте их на сайте приёмной комиссии.`
              : `${catalogStats.total.toLocaleString('en-US')} official Duolingo institutions in ${catalogStats.countries} countries. Coordinates and cities are verified against Wikipedia/Wikidata. DET score thresholds and categories are catalogue estimates — verify them with the university.`}
          </p>
        )}

        {/* Category Pills */}
        <div className="flex flex-wrap items-center gap-2 pt-2 border-t border-neutral-100">
          <span className="text-xs font-bold text-neutral-400 flex items-center gap-1 mr-2">
            <Filter className="w-3.5 h-3.5" /> {t.categoriesLabel}
          </span>
          {categories.map((cat) => (
            <button
              key={cat}
              onClick={() => setSelectedCategory(cat)}
              className={`px-3 py-1.5 rounded-full text-xs font-bold transition-all cursor-pointer ${
                selectedCategory === cat
                  ? 'bg-[#0E1012] text-[#D2F544] shadow-sm'
                  : 'bg-neutral-100 text-neutral-600 hover:bg-neutral-200'
              }`}
            >
              {cat === 'All' ? t.allCategories : cat}
            </button>
          ))}
        </div>
      </div>

      {/* Map and Stats Section */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-8 items-start">
        {/* Interactive Map (8 cols) */}
        <div className="lg:col-span-8 bg-neutral-900 rounded-3xl overflow-hidden border border-neutral-800 shadow-xl relative">
          {/* Map Top Bar */}
          <div className="bg-[#111315] px-6 py-3 border-b border-neutral-800 flex items-center justify-between text-xs text-neutral-400">
            <div className="flex items-center gap-2">
              <span className="w-2 h-2 rounded-full bg-[#D2F544] animate-pulse" />
              <span>{t.mapHeading}</span>
            </div>
            <div className="flex items-center gap-4">
              <span className="hidden sm:inline">{locale === 'ru' ? 'Пины: подтверждённые координаты' : 'Pins: verified coordinates'}</span>
              <span data-testid="map-found-count" className="font-mono text-[#D2F544] font-bold">{t.foundLabel} {filteredInstitutions.length}</span>
            </div>
          </div>

          {/* Leaflet Container */}
          <div
            ref={mapContainerRef}
            className="w-full h-[520px] bg-neutral-900 z-10"
            style={{ minHeight: '520px' }}
          />

          {/* Selected Institution Banner if any */}
          {selectedInstitution && (
            <div className="absolute bottom-4 left-4 right-4 bg-white/95 backdrop-blur-md p-4 rounded-2xl border border-neutral-200 shadow-lg z-20 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div>
                <span className="text-[10px] font-bold uppercase tracking-wider text-emerald-700 bg-emerald-100 px-2 py-0.5 rounded-full">
                  {selectedInstitution.category}
                </span>
                <span className={`ml-2 text-[10px] font-bold uppercase tracking-wider px-2 py-0.5 rounded-full ${selectedInstitution.source === 'duolingo' ? 'bg-emerald-100 text-emerald-700' : 'bg-amber-100 text-amber-800'}`}>
                  {selectedInstitution.source === 'duolingo' ? 'DET official' : 'DET extended'}
                </span>
                <p className="text-base font-extrabold text-[#0E1012] mt-1">
                  {selectedInstitution.name}
                </p>
                <p className="text-xs text-neutral-500">
                  📍 {formatLocation(selectedInstitution, locale)} • {t.minScoreLabel}{' '}
                  <strong className="text-emerald-700">
                    {selectedInstitution.minScore > 0 ? `${selectedInstitution.minScore}+` : (locale === 'ru' ? 'не подтверждён' : 'not confirmed')}
                  </strong>
                </p>
              </div>

              <div className="flex items-center gap-2">
                <a
                  href={safeExternalUrl(selectedInstitution.websiteUrl)}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="bg-[#0E1012] hover:bg-neutral-800 text-[#D2F544] px-4 py-2 rounded-full text-xs font-bold inline-flex items-center gap-1.5 transition-colors"
                >
                  {t.admissionsSite} <ExternalLink className="w-3.5 h-3.5" />
                </a>
              </div>
            </div>
          )}
        </div>

        {/* Institutions List / Sidebar (4 cols) */}
        <div className="lg:col-span-4 space-y-4">
          <div className="bg-white p-5 rounded-3xl border border-neutral-200 shadow-sm flex items-center justify-between">
            <div>
              <h2 className="text-base font-black uppercase text-[#0E1012]">
                {t.sidebarTitle}
              </h2>
              <p className="text-xs text-neutral-400">
                {t.sidebarSubtitle}
              </p>
            </div>
            <Link
              href="/test"
              className="bg-[#D2F544] hover:bg-[#C4F22C] text-[#0C2418] text-xs font-black px-3.5 py-1.5 rounded-full transition-transform active:scale-95 shadow-sm inline-flex items-center gap-1"
            >
              {t.sidebarTakeTest} <ArrowRight className="w-3 h-3" />
            </Link>
          </div>

          {loading ? (
            <div className="bg-white p-8 rounded-3xl border border-neutral-200 text-center py-12">
              <div className="w-7 h-7 border-2 border-neutral-300 border-t-[#0C2418] rounded-full animate-spin mx-auto mb-3" />
              <span className="text-xs text-neutral-400 font-medium">{t.loadingCatalog}</span>
            </div>
          ) : filteredInstitutions.length === 0 ? (
            <div className="bg-white p-8 rounded-3xl border border-neutral-200 text-center py-12 space-y-3">
              <GraduationCap className="w-8 h-8 text-neutral-400 mx-auto" />
              <h3 className="text-sm font-bold text-neutral-800">{t.notFoundTitle}</h3>
              <p className="text-xs text-neutral-400">{t.notFoundDesc}</p>
            </div>
          ) : (
            <div
              role="listbox"
              aria-label={t.sidebarTitle}
              tabIndex={0}
              onKeyDown={(event) => {
                if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return;
                const items = Array.from(
                  event.currentTarget.querySelectorAll<HTMLElement>('[role="option"]')
                );
                if (items.length === 0) return;
                event.preventDefault();
                const current = items.indexOf(document.activeElement as HTMLElement);
                let next = current;
                if (event.key === 'ArrowDown') next = current < 0 ? 0 : Math.min(items.length - 1, current + 1);
                if (event.key === 'ArrowUp') next = current < 0 ? 0 : Math.max(0, current - 1);
                if (event.key === 'Home') next = 0;
                if (event.key === 'End') next = items.length - 1;
                items[next]?.focus();
              }}
              className="space-y-3 max-h-[460px] overflow-y-auto pr-1 rounded-2xl focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#0E1012]/30"
            >
              {filteredInstitutions.slice(0, 100).map((inst) => {
                const isSelected = selectedInstitution?.id === inst.id;
                return (
                  <div
                    key={inst.id}
                    role="option"
                    tabIndex={isSelected ? 0 : -1}
                    aria-selected={isSelected}
                    onClick={() => handleFocusInstitution(inst)}
                    onKeyDown={(event) => {
                      if (event.key === 'Enter' || event.key === ' ') {
                        event.preventDefault();
                        handleFocusInstitution(inst);
                      }
                    }}
                    className={`p-4 rounded-2xl border transition-all cursor-pointer text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#0E1012]/40 ${
                      isSelected
                        ? 'bg-neutral-900 text-white border-neutral-800 shadow-md scale-[1.01]'
                        : 'bg-white hover:bg-neutral-50 border-neutral-200'
                    }`}
                  >
                    <div className="flex items-start justify-between gap-2 mb-1.5">
                      <span
                        className={`text-[10px] font-bold uppercase tracking-wider px-2 py-0.5 rounded-full ${
                          isSelected
                            ? 'bg-[#D2F544]/20 text-[#D2F544]'
                            : 'bg-emerald-100 text-emerald-800'
                        }`}
                      >
                        {inst.category}
                      </span>
                      <span
                        className={`text-xs font-black font-mono px-2 py-0.5 rounded-lg ${
                          isSelected
                            ? 'bg-[#D2F544] text-[#0C2418]'
                            : 'bg-neutral-900 text-white'
                        }`}
                      >
                        {inst.minScore > 0 ? inst.minScore : '—'}
                      </span>
                    </div>

                    <p className={`text-sm font-bold leading-snug mb-1 ${isSelected ? 'text-white' : 'text-[#0E1012]'}`}>
                      {inst.name}
                    </p>

                    {inst.subscoreReqs && locale === 'ru' && (
                      <p className={`text-[11px] mb-2 leading-relaxed ${isSelected ? 'text-neutral-300' : 'text-neutral-600'}`}>
                        {inst.subscoreReqs}
                      </p>
                    )}

                    <div className={`text-xs flex items-center justify-between ${isSelected ? 'text-neutral-400' : 'text-neutral-500'}`}>
                      <span>📍 {formatLocation(inst, locale)}</span>
                    </div>
                  </div>
                );
              })}
              {filteredInstitutions.length > 100 && (
                <div className="p-3 text-center bg-neutral-50 rounded-xl border border-neutral-200/80 text-[11px] font-semibold text-neutral-500">
                  {locale === 'ru' ? `Показаны первые 100 из ${filteredInstitutions.length.toLocaleString('ru-RU')} вузов. Уточните поиск или фильтры для точной выборки.` : `Showing the first 100 of ${filteredInstitutions.length.toLocaleString('en-US')} institutions. Narrow the search or filters for a precise list.`}
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
