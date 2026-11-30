export function abnormalDismissKey(sessionId: string, eventId: number): string {
  return `go-zero-abnormal-login-dismissed:${sessionId}:${eventId}`;
}

export function isAbnormalDismissed(storage: Storage, key: string): boolean {
  try { return storage.getItem(key) === '1'; } catch { return false; }
}

export function dismissAbnormal(storage: Storage, key: string): void {
  try { storage.setItem(key, '1'); } catch { /* 存储受限时只在当前页面关闭。 */ }
}
