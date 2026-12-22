import { useMemo, useState } from "react";
import qrcode from "qrcode-generator";
import { Modal } from "./Modal";
import { Icon } from "./Icon";
import { primaryBtnCls, smallBtnCls } from "./ui";
import { useT } from "../lib/i18n";

const QUIET = 4;

/** Renders `value` as a crisp SVG QR code (always dark-on-light for scanning). */
export function QrCode({ value, className }: { value: string; className?: string }) {
  const { t } = useT();
  const { size, path, failed } = useMemo(() => {
    try {
      const qr = qrcode(0, "M");
      qr.addData(value, "Byte");
      qr.make();
      const n = qr.getModuleCount();
      let d = "";
      for (let r = 0; r < n; r++) {
        for (let c = 0; c < n; c++) {
          if (qr.isDark(r, c)) d += `M${c + QUIET} ${r + QUIET}h1v1h-1z`;
        }
      }
      return { size: n + QUIET * 2, path: d, failed: false };
    } catch {
      return { size: 0, path: "", failed: true };
    }
  }, [value]);

  if (failed) {
    return (
      <div className={className}>
        <span className="text-[12px] text-danger">{t("内容过长，无法生成二维码")}</span>
      </div>
    );
  }
  return (
    <svg
      viewBox={`0 0 ${size} ${size}`}
      className={className}
      role="img"
      aria-label="QR code"
      shapeRendering="crispEdges"
    >
      <rect width={size} height={size} fill="#fff" />
      <path d={path} fill="#000" />
    </svg>
  );
}

export function QrCodeModal({
  title,
  subtitle,
  value,
  onClose,
}: {
  title: string;
  subtitle?: string;
  value: string;
  onClose: () => void;
}) {
  const { t } = useT();
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard unavailable.
    }
  };
  return (
    <Modal
      title={title}
      onClose={onClose}
      size="sm"
      footer={
        <>
          <button type="button" onClick={onClose} className={smallBtnCls}>
            {t("关闭")}
          </button>
          <button type="button" onClick={() => void copy()} className={primaryBtnCls}>
            <Icon name={copied ? "check" : "copy"} className="size-3.5" />
            {copied ? t("已复制") : t("复制链接")}
          </button>
        </>
      }
    >
      <div className="flex flex-col items-center gap-3">
        {subtitle && <div className="text-center text-[12px] text-muted">{subtitle}</div>}
        <div className="w-full max-w-[280px] rounded-2xl border border-line bg-white p-3 shadow-card">
          <QrCode value={value} className="h-auto w-full" />
        </div>
        <div className="w-full rounded-xl border border-line bg-panel-2/40 px-3 py-2 text-center font-mono text-[11px] leading-relaxed break-all text-muted select-all">
          {value}
        </div>
        <p className="text-center text-[11px] leading-relaxed text-faint">
          {t("用手机客户端扫描二维码以导入该节点或订阅。")}
        </p>
      </div>
    </Modal>
  );
}
