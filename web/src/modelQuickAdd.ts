import { ref } from 'vue'
import { all, api, ApiError } from './api'
import { useAction, validText } from './composables'
import { t } from './i18n'
import { fillModelForm, modelPayload, type ModelForm } from './modelForm'
import { showErrorToast, showSuccessToast, showWarningToast } from './toast'
import type { Model } from './types'

export type ModelQuickAddInput = { code: string; name: string }

// 与后端 GuessModelSpec 的识别规则一致。向量模型必须填写维度，重排模型也不能按对话模型创建，
// 两者都要到“模型”页新建。
export function looksLikeNonChatModel(code: string) {
  const base = code.slice(code.lastIndexOf('/') + 1).toLowerCase()
  return base.includes('rerank') || base.includes('embed') || base.startsWith('bge-')
}

// 在服务商弹窗里快速创建对话模型：新建后立即启用，因为停用的模型不能建立映射。
// 编码已存在时不重复创建，直接交给 select 勾选。
export function useModelQuickAdd(models: () => Model[], select: (model: Model) => void) {
  const { busy: adding, run } = useAction()
  const open = ref(false)
  // 弹窗打开期间新增的模型，父组件传入的列表里还没有。
  const added = ref<Model[]>([])

  function finish(model: Model, message: string) {
    select(model)
    open.value = false
    showSuccessToast(message)
  }

  // 列表只含启用的模型，编码冲突时再查一次全部模型，区分“已停用”和“刚被其他人创建”。
  async function resolveConflict(code: string, error: unknown) {
    if (!(error instanceof ApiError) || error.code !== 'CONFLICT') throw error
    const existing = (await all<Model>('/models')).find((model) => model.code === code)
    if (!existing) throw error
    if (existing.status !== 'ACTIVE') {
      showWarningToast(t('providers.quickAddDisabled', { name: existing.name }))
      return
    }
    added.value.unshift(existing)
    finish(existing, t('providers.quickAddExisting', { name: existing.name }))
  }

  function add(input: ModelQuickAddInput) {
    const code = input.code.trim()
    const name = input.name.trim()
    if (!code || !name) {
      showErrorToast(t('providers.quickAddRequired'))
      return
    }
    if (!validText(code, 128) || !validText(name, 128)) {
      showErrorToast(t('common.byteLimit'))
      return
    }
    const existing = models().find((model) => model.code === code)
    if (existing) {
      finish(existing, t('providers.quickAddExisting', { name: existing.name }))
      return
    }
    if (looksLikeNonChatModel(code)) {
      showWarningToast(t('providers.quickAddUnsupported'))
      return
    }
    void run(async () => {
      const form = {} as ModelForm
      fillModelForm(form, null)
      Object.assign(form, { code, name })
      let created: Model
      try {
        created = await api<Model>('/models', 'POST', modelPayload(form))
      } catch (error) {
        await resolveConflict(code, error)
        return
      }
      try {
        await api(`/models/${created.id}/status`, 'PATCH', { status: 'ACTIVE' })
      } catch {
        showErrorToast(t('providers.quickAddEnableFailed', { name }))
        return
      }
      const model: Model = { ...created, status: 'ACTIVE' }
      added.value.unshift(model)
      finish(model, t('providers.quickAddCreated', { name }))
    })
  }

  return { open, added, adding, add }
}
