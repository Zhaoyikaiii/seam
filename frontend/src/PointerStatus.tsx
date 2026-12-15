import { useI18n } from "./i18n";

export function Latency({ ms }: { ms: number }) {
  const { t } = useI18n();
  const value = ms >= 0 ? (ms < 0.1 ? "<0.1" : ms.toFixed(ms < 10 ? 1 : 0)) : "—";
  const label = t("status.rtt", { value });
  return <span className="link-rtt" aria-label={label} title={label}>{value} ms</span>;
}

export function PointerActive() {
  const { t } = useI18n();
  return <span className="pointer-active">{t("matrix.ptrActive")}</span>;
}
