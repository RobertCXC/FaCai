export interface FormatAmountYuanOptions {
  signed?: boolean;
  zeroAsEmpty?: boolean;
  space?: boolean;
  empty?: string;
}

export function formatAmountYuan(
  amountYuan: number | null | undefined,
  opts: FormatAmountYuanOptions = {},
): string {
  const { signed = false, zeroAsEmpty = false, space = true, empty = '-' } = opts;
  if (amountYuan == null || !Number.isFinite(amountYuan)) return empty;
  if (zeroAsEmpty && amountYuan <= 0) return empty;
  const sep = space ? ' ' : '';
  const sign = signed && amountYuan > 0 ? '+' : '';
  const abs = Math.abs(amountYuan);
  if (abs >= 1e8) {
    return `${sign}${(amountYuan / 1e8).toFixed(2)}${sep}亿`;
  }
  if (abs >= 1e4) {
    return `${sign}${Math.round(amountYuan / 1e4).toLocaleString()}${sep}万`;
  }
  return `${sign}${Math.round(amountYuan).toLocaleString()}${sep}元`;
}

export function formatSignedAmountYuan(amountYuan: number | null | undefined): string {
  return formatAmountYuan(amountYuan, { signed: true });
}

export function formatAmountYuanShort(amountYuan: number | null | undefined): string {
  return formatAmountYuan(amountYuan, { zeroAsEmpty: true, space: false, empty: '—' });
}

export interface FormatPctOptions {
  signed?: boolean;
  decimals?: number;
  empty?: string;
}

export function formatPct(
  val: number | null | undefined,
  opts: FormatPctOptions = {},
): string {
  const { signed = true, decimals = 2, empty = '-' } = opts;
  if (val == null || !Number.isFinite(val)) return empty;
  const sign = signed && val > 0 ? '+' : '';
  return `${sign}${val.toFixed(decimals)}%`;
}

export function formatShortTime(iso: string): string {
  try {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso.slice(0, 16);
    const mm = String(d.getMonth() + 1).padStart(2, '0');
    const dd = String(d.getDate()).padStart(2, '0');
    const hh = String(d.getHours()).padStart(2, '0');
    const mi = String(d.getMinutes()).padStart(2, '0');
    return `${mm}-${dd} ${hh}:${mi}`;
  } catch {
    return iso.slice(0, 16);
  }
}

export function formatDateTime(iso: string): string {
  try {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso.slice(0, 16);
    const yyyy = d.getFullYear();
    const mm = String(d.getMonth() + 1).padStart(2, '0');
    const dd = String(d.getDate()).padStart(2, '0');
    const hh = String(d.getHours()).padStart(2, '0');
    const mi = String(d.getMinutes()).padStart(2, '0');
    return `${yyyy}-${mm}-${dd} ${hh}:${mi}`;
  } catch {
    return iso.slice(0, 16);
  }
}

export function formatCstDateTime(iso?: string | null): string {
  if (!iso) return '—';
  try {
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso.slice(0, 16).replace('T', ' ');
    return new Intl.DateTimeFormat('zh-CN', {
      timeZone: 'Asia/Shanghai',
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      hour12: false,
    })
      .format(d)
      .replace(/\//g, '-');
  } catch {
    return iso.slice(0, 16).replace('T', ' ');
  }
}
