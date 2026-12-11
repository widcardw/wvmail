<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Dialog } from '@ark-ui/vue/dialog'
import { AIAssistService, ConfigService } from '#/wvmail/services'
import { useI18n } from '~/i18n'
import { llmModels } from '~/composables/llm-models'
import type { AppConfig, LLMConfig } from '~/types/config'
import type { AIAssistMode, AIAssistSelection } from '~/types/ai-assist'
import UiAlert from '~/components/ui/UiAlert.vue'
import UiCheckbox from '~/components/ui/UiCheckbox.vue'
import UiDialog from '~/components/ui/UiDialog.vue'
import UiDialogHeader from '~/components/ui/UiDialogHeader.vue'
import UiSelect from '~/components/ui/UiSelect.vue'

const PI_DEFAULT_MODEL = '__pi_default__'

const props = defineProps<{
  open: boolean
  mode: AIAssistMode
}>()

const emit = defineEmits<{
  'update:open': [open: boolean]
  confirm: [selection: AIAssistSelection, dontAsk: boolean]
}>()

const { t } = useI18n()

const loading = ref(false)
const error = ref('')
const config = ref<AppConfig | null>(null)
const llmConfigs = ref<LLMConfig[]>([])
const piModels = ref<string[]>([])
const selectedProvider = ref('')
const selectedModel = ref('')
const dontAsk = ref(false)

const isTranslation = computed(() => props.mode === 'translate')
const title = computed(
  () =>
    t(isTranslation.value ? 'mail.aiConfirm.title.translate' : 'mail.aiConfirm.title.summarize'),
)
const body = computed(
  () =>
    t(isTranslation.value ? 'mail.aiConfirm.body.translate' : 'mail.aiConfirm.body.summarize'),
)
const confirmLabel = computed(
  () =>
    t(isTranslation.value ? 'mail.aiConfirm.confirm.translate' : 'mail.aiConfirm.confirm.summarize'),
)

const piEnabled = computed(() => config.value?.TranslationConfig?.LocalAgent?.Enabled === true)

const providerOptions = computed(() => {
  const options = llmConfigs.value.map((cfg) => ({
    label: cfg.Name,
    value: `llm:${cfg.Name}`,
  }))
  if (piEnabled.value) {
    options.push({ label: t('mail.aiConfirm.pi_label'), value: 'pi' })
  }
  if (isTranslation.value && config.value?.TranslationConfig?.DeepLAuthKey) {
    options.push({ label: 'DeepL', value: 'deepl' })
  }
  return options
})

const selectedConfig = computed(() => {
  if (!selectedProvider.value.startsWith('llm:')) return null
  const name = selectedProvider.value.slice(4)
  return llmConfigs.value.find((cfg) => cfg.Name === name) ?? null
})

const modelOptions = computed(() => {
  if (selectedProvider.value === 'pi') {
    return [
      { label: t('mail.aiConfirm.pi_default'), value: PI_DEFAULT_MODEL },
      ...piModels.value.map((model) => ({ label: model, value: model })),
    ]
  }
  return llmModels(selectedConfig.value ?? undefined).map((model) => ({
    label: model,
    value: model,
  }))
})

const canConfirm = computed(() => {
  if (loading.value || !selectedProvider.value) return false
  if (selectedProvider.value === 'deepl' || selectedProvider.value === 'pi') return true
  return Boolean(selectedConfig.value && selectedModel.value)
})

const warning = computed(() => {
  if (
    isTranslation.value &&
    selectedProvider.value === 'deepl' &&
    !config.value?.TranslationConfig?.DeepLAuthKey
  ) {
    return t('mail.aiConfirm.deepl_no_key')
  }
  if (selectedProvider.value.startsWith('llm:') && !selectedModel.value) {
    return t('mail.aiConfirm.no_model')
  }
  if (
    llmConfigs.value.length === 0 &&
    !piEnabled.value &&
    !(isTranslation.value && config.value?.TranslationConfig?.DeepLAuthKey)
  ) {
    return t('mail.aiConfirm.no_llm')
  }
  return ''
})

function modelsFor(name: string): string[] {
  return llmModels(llmConfigs.value.find((item) => item.Name === name))
}

function providerKeyFor(selection: AppConfig['TranslationConfig']['TranslationProvider']): string {
  const kind = (selection?.Kind || 'llm').toLowerCase()
  if (kind === 'pi' && piEnabled.value) return 'pi'
  if (kind === 'deepl' && isTranslation.value) return 'deepl'
  const name = selection?.Name || ''
  if (name && llmConfigs.value.some((cfg) => cfg.Name === name)) {
    return `llm:${name}`
  }
  return llmConfigs.value[0] ? `llm:${llmConfigs.value[0].Name}` : ''
}

function modelFor(selection: AppConfig['TranslationConfig']['TranslationProvider']): string {
  if (selectedProvider.value === 'pi') return selection?.Model || PI_DEFAULT_MODEL
  if (!selectedProvider.value.startsWith('llm:')) return ''
  const models = modelsFor(selectedProvider.value.slice(4))
  const saved = selection?.Model ?? ''
  return saved && models.includes(saved) ? saved : (models[0] ?? '')
}

function reset() {
  loading.value = true
  error.value = ''
  dontAsk.value = false
  selectedProvider.value = ''
  selectedModel.value = ''
  piModels.value = []
  llmConfigs.value = []
  config.value = null
}

async function loadPiModels() {
  try {
    piModels.value = await AIAssistService.ListPiModels(
      config.value?.TranslationConfig?.LocalAgent?.BinaryPath ?? '',
    )
  } catch {
    piModels.value = []
  }
}

async function load() {
  reset()
  try {
    const cfg = await ConfigService.GetConfig()
    config.value = cfg
    llmConfigs.value = (cfg.LLMConfigs ?? []) as LLMConfig[]
    const selection = isTranslation.value
      ? cfg.TranslationConfig?.TranslationProvider
      : cfg.TranslationConfig?.SummaryProvider
    selectedProvider.value = providerKeyFor(selection)
    selectedModel.value = modelFor(selection)
    if (selectedProvider.value === 'pi') void loadPiModels()
  } catch (loadError) {
    error.value = String(loadError)
  } finally {
    loading.value = false
  }
}

watch(
  () => props.open,
  (open) => {
    if (open) void load()
  },
)

function onProviderChange(value: string) {
  selectedProvider.value = value
  if (value === 'pi') {
    selectedModel.value = PI_DEFAULT_MODEL
    void loadPiModels()
    return
  }
  if (!value.startsWith('llm:')) {
    selectedModel.value = ''
    return
  }
  selectedModel.value = modelsFor(value.slice(4))[0] ?? ''
}

function confirm() {
  if (!canConfirm.value) return
  const selection: AIAssistSelection =
    selectedProvider.value === 'deepl'
      ? { engine: 'deepl' }
      : selectedProvider.value === 'pi'
        ? {
            engine: 'pi',
            llmModel: selectedModel.value === PI_DEFAULT_MODEL ? '' : selectedModel.value,
          }
        : {
            engine: 'llm',
            llmConfigName: selectedConfig.value?.Name ?? '',
            llmModel: selectedModel.value,
          }
  emit('confirm', selection, dontAsk.value)
}
</script>

<template>
  <UiDialog
    :open="open"
    :busy="loading"
    :close-on-interact-outside="false"
    @update:open="emit('update:open', $event)"
  >
    <UiDialogHeader :title="title" :close-label="t('cancel')" @close="emit('update:open', false)" />
    <div class="dlg-body ai-confirm">
      <Dialog.Description class="ai-confirm__intro">{{ body }}</Dialog.Description>
      <UiAlert class="ai-confirm__alert" tone="warning" icon="i-ri:shield-keyhole-line">
        {{ t('mail.aiConfirm.warning') }}
      </UiAlert>

      <p v-if="loading" class="ai-confirm__state">{{ t('mail.aiConfirm.loading') }}</p>
      <UiAlert v-else-if="error" tone="error">{{ error }}</UiAlert>
      <template v-else>
        <label class="field">
          <span class="field__label">{{ t('mail.aiConfirm.provider') }}</span>
          <UiSelect
            :options="providerOptions"
            :model-value="selectedProvider"
            :disabled="providerOptions.length === 0"
            width="100%"
            @update:model-value="onProviderChange"
          />
        </label>

        <label v-if="selectedProvider.startsWith('llm:') || selectedProvider === 'pi'" class="field">
          <span class="field__label">{{ t('mail.aiConfirm.model') }}</span>
          <UiSelect
            :options="modelOptions"
            :model-value="selectedModel"
            :disabled="modelOptions.length === 0"
            width="100%"
            @update:model-value="selectedModel = $event"
          />
        </label>

        <UiAlert v-if="warning" tone="warning">{{ warning }}</UiAlert>

        <UiCheckbox v-model:checked="dontAsk" class="ai-confirm__dont-ask">
          {{ t('mail.aiConfirm.dont_ask') }}
        </UiCheckbox>
      </template>
    </div>
    <div class="dlg-foot">
      <button type="button" class="btn" @click="emit('update:open', false)">
        {{ t('cancel') }}
      </button>
      <button type="button" class="btn btn--primary" :disabled="!canConfirm" @click="confirm">
        {{ confirmLabel }}
      </button>
    </div>
  </UiDialog>
</template>

<style scoped>
.ai-confirm__intro {
  margin: 0 0 12px;
  color: var(--color-text-2);
  font-size: 13px;
  line-height: 1.6;
}
.ai-confirm__alert {
  margin-bottom: 14px;
}
.ai-confirm .field {
  margin-bottom: 12px;
}
.ai-confirm__dont-ask {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 14px;
  font-size: 13px;
  cursor: pointer;
}
.ai-confirm__state {
  margin: 0;
  color: var(--color-text-3);
  font-size: 13px;
}
</style>
