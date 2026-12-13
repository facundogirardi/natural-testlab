async function request<T>(method: string, url: string, body?: BodyInit, json = true): Promise<T> {
  const headers: Record<string, string> = {};
  if (body && json) headers["Content-Type"] = "application/json";
  const res = await fetch(url, { method, body, headers });
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error((data as { error?: string }).error ?? `Error ${res.status}`);
  return data as T;
}

export const api = {
  get: <T>(url: string) => request<T>("GET", url),
  post: <T>(url: string, body?: unknown) => request<T>("POST", url, body === undefined ? undefined : JSON.stringify(body)),
  put: <T>(url: string, body: unknown) => request<T>("PUT", url, JSON.stringify(body)),
  del: (url: string) => request<void>("DELETE", url),
  upload: <T>(url: string, form: FormData) => request<T>("POST", url, form, false),
};

export const prog = (p: string) => `/api/programas/${encodeURIComponent(p)}`;

const dtf = new Intl.DateTimeFormat("es-AR", { dateStyle: "short", timeStyle: "short" });
export const fmtDate = (iso: string) => dtf.format(new Date(iso));
