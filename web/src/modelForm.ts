import { validText } from './composables'
import { t } from './i18n'
import { knowledgeModelCompatible, maxVectorDimensions } from './knowledgeRules'
import type { Model, ModelProviderMapping, Modality, ModelType } from './types'

// 模型编辑表单与服务商优先级的校验和展示规则，均为无副作用的纯函数。
export const modalities: Modality[] = ['TEXT', 'IMAGE', 'AUDIO', 'VIDEO']
export const modelTypes: ModelType[] = ['CHAT', 'EMBEDDING', 'RERANK']
// 与知识库索引和后端校验一致：向量维度 1～2000。
export const maxEmbeddingDimensions = maxVectorDimensions
// 早期允许登记到 4000 维；不支持自定义维度的存量模型只能原样保留超限的维度。
const legacyMaxEmbeddingDimensions = 4000

export type ModelForm = {
  name: string
  code: string
  publisherProviderId: string
  modelType: ModelType
  inputModalities: Modality[]
  // 数字输入框的原始文本，提交前再转换并校验。
  embeddingDimensions: string
  supportsCustomDimensions: boolean
  maxInputTokens: string
  remark: string
}

export function fillModelForm(form: ModelForm, model: Model | null) {
  Object.assign(form, {
    name: model?.name ?? '',
    code: model?.code ?? '',
    publisherProviderId: model?.publisherProviderId ?? '',
    modelType: model?.modelType ?? 'CHAT',
    inputModalities: [...(model?.inputModalities ?? ['TEXT'])],
    embeddingDimensions: model?.embeddingDimensions?.toString() ?? '',
    supportsCustomDimensions: model?.supportsCustomDimensions ?? false,
    maxInputTokens: model?.maxInputTokens?.toString() ?? '',
    remark: model?.remark ?? '',
  })
}

function positiveInteger(value: string, max = Number.MAX_SAFE_INTEGER) {
  const text = String(value).trim()
  if (!/^[1-9]\d*$/.test(text)) return null
  const parsed = Number(text)
  return parsed <= max && parsed <= 2147483647 ? parsed : null
}

// 编辑不支持自定义维度的存量模型时，维度保持原值不变即可保存，即使超过新上限。
function keepsLegacyDimensions(form: ModelForm, original: Model | null) {
  const dimensions = positiveInteger(form.embeddingDimensions, legacyMaxEmbeddingDimensions)
  return (
    dimensions !== null &&
    dimensions > maxEmbeddingDimensions &&
    !form.supportsCustomDimensions &&
    original?.modelType === 'EMBEDDING' &&
    !original.supportsCustomDimensions &&
    original.embeddingDimensions === dimensions
  )
}

// 维度输入框的上限：存量超限模型放宽到它的原维度，让浏览器校验放行原值，具体规则仍由 modelFormError 判断。
export function dimensionsInputMax(original: Model | null) {
  const dimensions = original?.embeddingDimensions ?? 0
  return original?.modelType === 'EMBEDDING' &&
    !original.supportsCustomDimensions &&
    dimensions > maxEmbeddingDimensions
    ? dimensions
    : maxEmbeddingDimensions
}

// 校验通过时返回空字符串，否则返回首个错误提示；original 为正在编辑的模型。
export function modelFormError(form: ModelForm, original: Model | null = null) {
  if (
    !validText(form.name, 128) ||
    !validText(form.code, 128) ||
    (form.remark !== '' && !validText(form.remark, 2000))
  )
    return t('common.byteLimit')
  if (form.modelType === 'CHAT' && !form.inputModalities.length) return t('models.modalityRequired')
  if (form.modelType === 'EMBEDDING') {
    if (
      positiveInteger(form.embeddingDimensions, maxEmbeddingDimensions) === null &&
      !keepsLegacyDimensions(form, original)
    )
      return t('models.dimensionsInvalid', { max: maxEmbeddingDimensions })
  }
  const maxInputTokensRequired = form.modelType === 'EMBEDDING'
  if (
    (maxInputTokensRequired || String(form.maxInputTokens).trim() !== '') &&
    positiveInteger(form.maxInputTokens) === null
  )
    return t('models.maxInputTokensInvalid')
  return ''
}

// 按类型组装请求体：维度只在向量模型上提交，输入类型只对对话模型有意义；
// 最大输入长度对所有类型都可填写，向量模型必填。
export function modelPayload(form: ModelForm) {
  const embedding = form.modelType === 'EMBEDDING'
  return {
    code: form.code,
    name: form.name,
    publisherProviderId: form.publisherProviderId || null,
    modelType: form.modelType,
    inputModalities: form.modelType === 'CHAT' ? [...form.inputModalities] : ['TEXT'],
    embeddingDimensions: embedding ? positiveInteger(form.embeddingDimensions) : null,
    supportsCustomDimensions: embedding && form.supportsCustomDimensions,
    maxInputTokens: positiveInteger(form.maxInputTokens),
    remark: form.remark,
  }
}

// 列表和授权选择器里展示的规格标签。
export function modelSpecTags(model: Model) {
  if (model.modelType === 'EMBEDDING') {
    const tags = [t('models.dimensionsTag', { value: model.embeddingDimensions ?? '-' })]
    if (model.supportsCustomDimensions) tags.push(t('models.customDimensionsTag'))
    if (!knowledgeModelCompatible(model))
      tags.push(t('models.knowledgeUnavailableTag', { max: maxVectorDimensions }))
    return tags
  }
  if (model.modelType === 'CHAT') return model.inputModalities.map((value) => t(`models.${value}`))
  return []
}

// 优先级为 1 到 100 的整数。
export function validPriority(value: string) {
  return /^(?:[1-9]|[1-9]\d|100)$/.test(value)
}

export function providerRoutingAvailable(row: ModelProviderMapping) {
  return row.providerStatus === 'ACTIVE' && row.endpointConfigured && row.resourceAvailable
}

export function providerRoutingStatus(row: ModelProviderMapping) {
  if (row.providerStatus !== 'ACTIVE') return t('models.providerDisabled')
  if (!row.endpointConfigured) return t('models.providerNoEndpoint')
  if (!row.resourceAvailable) return t('models.providerNoResource')
  return t('models.providerAvailable')
}
