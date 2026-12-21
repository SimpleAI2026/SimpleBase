/**
 * 生成「站点发布安全」的 8 位项目 ID。
 *
 * 后端项目 ID 校验是 `^[A-Za-z0-9-]{8}$`，但站点发布要求 DNS 安全
 * （`project_id_not_dns_safe`：不含大写、首尾不是 `-`）。一键流程只产出
 * `[a-z0-9]{8}`，天然满足两者。使用 Web Crypto，避免 Math.random 的可预测性。
 */
const ALPHABET = 'abcdefghijklmnopqrstuvwxyz0123456789'
const ID_LENGTH = 8

export function genDnsSafeId(random: (n: number) => Uint8Array = defaultRandom): string {
  const bytes = random(ID_LENGTH)
  let out = ''
  for (let i = 0; i < ID_LENGTH; i++) {
    // 256 % 36 !== 0，取模有极小偏差；项目 ID 不是密钥，可接受。
    out += ALPHABET[bytes[i] % ALPHABET.length]
  }
  return out
}

function defaultRandom(n: number): Uint8Array {
  const bytes = new Uint8Array(n)
  const c = (globalThis as { crypto?: { getRandomValues?: (a: Uint8Array) => Uint8Array } }).crypto
  if (c?.getRandomValues) {
    c.getRandomValues(bytes)
  } else {
    for (let i = 0; i < n; i++) bytes[i] = Math.floor(Math.random() * 256)
  }
  return bytes
}

/** 校验项目名称：空串不报错（由提交按钮拦截），过长或含路径/控制字符返回 i18n 文案。 */
export function validateProjectName(raw: string, t: (key: string) => string): string {
  const n = raw.trim()
  if (!n) return ''
  if (n.length > 128) return t('components.createProject.nameTooLong')
  if (/[/\\]/.test(n) || /[\x00-\x1f]/.test(n)) return t('components.createProject.nameInvalid')
  return ''
}
