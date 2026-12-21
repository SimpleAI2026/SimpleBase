import type { SandboxCapabilities } from '../../services/types'

/**
 * 沙盒模板（镜像）的默认值与展示名，创建弹窗与列表「模板」列共用，保证同一镜像两处显示一致。
 *
 * 后端能力里 `default_template` 是别名（如 `base`），`images` 才是真实可选项（如 `host`）；
 * 别名不一定出现在 `images` 里，直接当初始值会让下拉空白（SB-02）。
 */
type TemplateCaps = Pick<SandboxCapabilities, 'images' | 'defaultImage' | 'defaultTemplate'>

/**
 * 创建弹窗的初始模板：`defaultTemplate` 在可选项内用它，否则 `defaultImage`，
 * 两者都不在则取第一项；没有能力信息或没有可选项时为空串（提交时省略，由后端取默认）。
 */
export function pickDefaultImage(caps: TemplateCaps | null | undefined): string {
  const images = caps?.images ?? []
  for (const candidate of [caps?.defaultTemplate, caps?.defaultImage]) {
    if (candidate && images.includes(candidate)) return candidate
  }
  return images[0] ?? ''
}

/**
 * 模板展示名：默认镜像带上它的别名（`host (base)`），其余原样显示。
 * 只改展示，提交值与存储值仍是镜像 id。
 *
 * 入参 `id` 有两种来源：创建弹窗的选项是镜像 id（`host`）；列表行来自后端 `alias` 字段，
 * 默认镜像的实例返回的是别名（`base`）。两种都要映射成同一个展示名，否则同一镜像两处不一致。
 * 别名本身也是可选镜像时它指向另一个镜像，不改写。
 */
export function templateLabel(caps: TemplateCaps | null | undefined, id: string): string {
  const alias = caps?.defaultTemplate
  const image = caps?.defaultImage
  if (!alias || !image || alias === image) return id
  if (id === image || (id === alias && !caps?.images?.includes(alias))) return `${image} (${alias})`
  return id
}
