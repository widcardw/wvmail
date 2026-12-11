<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from '~/i18n'
import UiSelect from '~/components/ui/UiSelect.vue'
import UiPasswordInput from '~/components/ui/UiPasswordInput.vue'
import UiFieldRow from '~/components/ui/UiFieldRow.vue'
import UiAlert from '~/components/ui/UiAlert.vue'
import UiSwitch from '~/components/ui/UiSwitch.vue'
import BusyButton from '~/components/ui/BusyButton.vue'
import { useAutoPersist } from '~/composables/use-autopersist'
import { useFeedbackStore } from '~/stores/feedback'
import { usePreferencesStore } from '~/stores/preferences'
import { AIAssistService, ConfigService } from '#/wvmail/services'
import type { AIProviderSelection, LLMConfig, LocalAgentInfo } from '#/wvmail/services'
import { llmModels } from '~/composables/llm-models'


const { t } = useI18n()
const fb = useFeedbackStore()
const preferences = usePreferencesStore()

const PI_DEFAULT_MODEL = '__pi_default__'

const targetLangOptions = computed(() => [
  { label: t('settings.aiAssistant.language.zh'), value: 'zh-CN' },
  { label: t('settings.aiAssistant.language.en'), value: 'en' },
])

const llmConfigs = ref<LLMConfig[]>([])
const piStatus = ref<LocalAgentInfo | null>(null)
const piModels = ref<string[]>([])
const piDetecting = ref(false)
const piTesting = ref(false)

const form = ref({
  DefaultTargetLang: 'zh-CN',
  DeepLAuthKey: '',
  TranslationProvider: 'llm',
  TranslationModel: '',
  SummaryProvider: 'llm',
  SummaryModel: '',
  PolishProvider: 'llm',
  PolishModel: '',
  LocalAgentEnabled: false,
  LocalAgentPath: '',
  LocalAgentModel: '',
})

const piStatusText = computed(() => {
  const info = piStatus.value
  if (!info) return ''
  if (info.available) {
    return t('settings.aiAssistant.local_agent_ready', { version: info.version || '' })
  }
  return info.message || t('settings.aiAssistant.local_agent_not_found')
})

function modelListFor(configName: string): string[] {
  return llmModels(llmConfigs.value.find((c) => c.Name === configName))
}

function isLLMKey(key: string): boolean {
  return key === 'llm' || key.startsWith('llm:')
}

function splitProviderKey(key: string): { kind: 'llm' | 'deepl' | 'pi'; name: string } {
  if (key === 'deepl' || key === 'pi') return { kind: key, name: '' }
  if (key.startsWith('llm:')) return { kind: 'llm', name: key.slice(4) }
  return { kind: 'llm', name: '' }
}

function providerKeyFrom(selection?: AIProviderSelection): string {
  const kind = (selection?.Kind || 'llm').toLowerCase()
  if (kind === 'deepl' || kind === 'pi') return kind
  return selection?.Name ? `llm:${selection.Name}` : 'llm'
}

const defaultLLMKey = computed(() =>
  llmConfigs.value[0] ? `llm:${llmConfigs.value[0].Name}` : 'llm',
)

function normalizeProviderKey(key: string, allowDeepL: boolean): string {
  if (key === 'deepl' && !allowDeepL) return defaultLLMKey.value
  if (key === 'pi' && !form.value.LocalAgentEnabled) return defaultLLMKey.value
  if (key === 'llm' || key === 'llm:') return defaultLLMKey.value
  return key
}

function defaultModelFor(key: string): string {
  if (key === 'pi') return PI_DEFAULT_MODEL
  if (!key.startsWith('llm:')) return ''
  return modelListFor(key.slice(4))[0] ?? ''
}

function modelForSelection(key: string, selection?: AIProviderSelection): string {
  if (key === 'pi') return selection?.Model || PI_DEFAULT_MODEL
  if (!key.startsWith('llm:')) return ''
  const models = modelListFor(key.slice(4))
  const saved = selection?.Model ?? ''
  if (saved) return saved
  return models[0] ?? ''
}

function providerOptions(allowDeepL: boolean) {
  const options = llmConfigs.value.map((cfg) => ({
    label: cfg.Name,
    value: `llm:${cfg.Name}`,
  }))
  if (form.value.LocalAgentEnabled) {
    options.push({ label: t('settings.aiAssistant.local_agent_provider'), value: 'pi' })
  }
  if (allowDeepL) options.push({ label: 'DeepL', value: 'deepl' })
  return options
}

const translationProviderOptions = computed(() => providerOptions(true))
const otherProviderOptions = computed(() => providerOptions(false))

function modelOptionsFor(key: string) {
  if (key === 'pi') {
    return [
      { label: t('settings.aiAssistant.local_agent_default_model'), value: PI_DEFAULT_MODEL },
      ...piModels.value.map((model) => ({ label: model, value: model })),
    ]
  }
  if (!key.startsWith('llm:')) return []
  return modelListFor(key.slice(4)).map((model) => ({ label: model, value: model }))
}

const translationModelOptions = computed(() => modelOptionsFor(form.value.TranslationProvider))
const summaryModelOptions = computed(() => modelOptionsFor(form.value.SummaryProvider))
const polishModelOptions = computed(() => modelOptionsFor(form.value.PolishProvider))

function onTargetLang(value: string) {
  form.value.DefaultTargetLang = value
  persistNow()
}

function onTranslationProvider(value: string) {
  form.value.TranslationProvider = normalizeProviderKey(value, true)
  form.value.TranslationModel = defaultModelFor(form.value.TranslationProvider)
  persistNow()
}

function onSummaryProvider(value: string) {
  form.value.SummaryProvider = normalizeProviderKey(value, false)
  form.value.SummaryModel = defaultModelFor(form.value.SummaryProvider)
  persistNow()
}

function onPolishProvider(value: string) {
  form.value.PolishProvider = normalizeProviderKey(value, false)
  form.value.PolishModel = defaultModelFor(form.value.PolishProvider)
  persistNow()
}

function onTranslationModel(value: string) {
  form.value.TranslationModel = value
  persistNow()
}

function onSummaryModel(value: string) {
  form.value.SummaryModel = value
  persistNow()
}

function onPolishModel(value: string) {
  form.value.PolishModel = value
  persistNow()
}

function ensureLLMSelection(providerField: string, modelField: string) {
  const fields = form.value as unknown as Record<string, string>
  const key = fields[providerField]
  if (!key.startsWith('llm:')) return
  const name = key.slice(4)
  const config = llmConfigs.value.find((cfg) => cfg.Name === name)
  if (!config) {
    fields[providerField] = defaultLLMKey.value
    fields[modelField] = defaultModelFor(defaultLLMKey.value)
    return
  }
  const models = modelListFor(name)
  if (!models.includes(fields[modelField])) {
    fields[modelField] = models[0] ?? ''
  }
}

function onDeepLKey(event: Event) {
  form.value.DeepLAuthKey = (event.target as HTMLInputElement).value
  persistNow()
}

function onSkipConfirmationChange(checked: boolean) {
  void preferences.setSkipAIAssistConfirmation(checked)
}

onMounted(async () => {
  try {
    const cfg = await ConfigService.GetConfig()
    if (cfg.TranslationConfig) {
      form.value.DefaultTargetLang =
        cfg.TranslationConfig.DefaultTargetLang === 'en' ? 'en' : 'zh-CN'
      form.value.DeepLAuthKey = cfg.TranslationConfig.DeepLAuthKey || ''
      form.value.LocalAgentEnabled = cfg.TranslationConfig.LocalAgent?.Enabled === true
      form.value.LocalAgentPath = cfg.TranslationConfig.LocalAgent?.BinaryPath || ''
      form.value.LocalAgentModel = cfg.TranslationConfig.LocalAgent?.Model || ''

      form.value.TranslationProvider = normalizeProviderKey(
        providerKeyFrom(cfg.TranslationConfig.TranslationProvider),
        true,
      )
      form.value.TranslationModel = modelForSelection(
        form.value.TranslationProvider,
        cfg.TranslationConfig.TranslationProvider,
      )
      form.value.SummaryProvider = normalizeProviderKey(
        providerKeyFrom(cfg.TranslationConfig.SummaryProvider),
        false,
      )
      form.value.SummaryModel = modelForSelection(
        form.value.SummaryProvider,
        cfg.TranslationConfig.SummaryProvider,
      )
      form.value.PolishProvider = normalizeProviderKey(
        providerKeyFrom(cfg.TranslationConfig.PolishProvider),
        false,
      )
      form.value.PolishModel = modelForSelection(
        form.value.PolishProvider,
        cfg.TranslationConfig.PolishProvider,
      )
    }
    llmConfigs.value = cfg.LLMConfigs || []
    // The first load may have seen an empty llmConfigs array; resolve bare
    // `llm` selections again now that the names are available.
    if (form.value.TranslationProvider === 'llm') {
      form.value.TranslationProvider = defaultLLMKey.value
      form.value.TranslationModel = defaultModelFor(form.value.TranslationProvider)
    }
    if (form.value.SummaryProvider === 'llm') {
      form.value.SummaryProvider = defaultLLMKey.value
      form.value.SummaryModel = defaultModelFor(form.value.SummaryProvider)
    }
    if (form.value.PolishProvider === 'llm') {
      form.value.PolishProvider = defaultLLMKey.value
      form.value.PolishModel = defaultModelFor(form.value.PolishProvider)
    }
    ensureLLMSelection('TranslationProvider', 'TranslationModel')
    ensureLLMSelection('SummaryProvider', 'SummaryModel')
    ensureLLMSelection('PolishProvider', 'PolishModel')
    if (form.value.LocalAgentEnabled) void detectPi()
  } catch (e) {
    console.error('Failed to load config', e)
  }
})

const persist = useAutoPersist()

function persistNow() {
  persist.schedule('translation', () => doPersist(), 250)
}

function selectionFromForm(key: string, model: string): AIProviderSelection {
  const { kind, name } = splitProviderKey(key)
  if (kind === 'llm') return { Kind: 'llm', Name: name, Model: model }
  if (kind === 'pi') {
    return { Kind: 'pi', Name: '', Model: model === PI_DEFAULT_MODEL ? '' : model }
  }
  return { Kind: 'deepl', Name: '', Model: '' }
}

async function doPersist() {
  const translation = selectionFromForm(
    form.value.TranslationProvider,
    form.value.TranslationModel,
  )
  const summary = selectionFromForm(form.value.SummaryProvider, form.value.SummaryModel)
  const polish = selectionFromForm(form.value.PolishProvider, form.value.PolishModel)
  // Keep the legacy fields coherent with the new selectors so an older build
  // (or a config read by another tool) still sees a sensible provider.
  try {
    await ConfigService.SaveTranslationConfig({
      DefaultTargetLang: form.value.DefaultTargetLang,
      DefaultEngine: translation.Kind === 'deepl' ? 'deepl' : 'llm',
      LLMConfigName: translation.Kind === 'llm' ? (translation.Name ?? '') : '',
      LLMModel: translation.Kind === 'llm' ? (translation.Model ?? '') : '',
      PolishLLMConfigName: polish.Kind === 'llm' ? (polish.Name ?? '') : '',
      PolishLLMModel: polish.Kind === 'llm' ? (polish.Model ?? '') : '',
      DeepLAuthKey: form.value.DeepLAuthKey,
      TranslationProvider: translation,
      SummaryProvider: summary,
      PolishProvider: polish,
      LocalAgent: {
        Enabled: form.value.LocalAgentEnabled,
        Kind: 'pi',
        BinaryPath: form.value.LocalAgentPath.trim(),
        Model: form.value.LocalAgentModel.trim(),
      },
    })
  } catch (e) {
    fb.error(String(e))
  }
}

function onLocalAgentToggle(checked: boolean) {
  form.value.LocalAgentEnabled = checked
  if (!checked) {
    // A Pi selection must not survive the provider being disabled.
    if (form.value.TranslationProvider === 'pi') onTranslationProvider(defaultLLMKey.value)
    if (form.value.SummaryProvider === 'pi') onSummaryProvider(defaultLLMKey.value)
    if (form.value.PolishProvider === 'pi') onPolishProvider(defaultLLMKey.value)
  }
  persistNow()
  if (checked && !form.value.LocalAgentPath.trim()) void detectPi()
}

async function detectPi() {
  piDetecting.value = true
  try {
    const info = await AIAssistService.DetectPi()
    piStatus.value = info
    if (info.path && !form.value.LocalAgentPath.trim()) {
      form.value.LocalAgentPath = info.path
      persistNow()
    }
    if (info.available) void loadPiModels()
  } catch (error) {
    fb.error(String(error))
  } finally {
    piDetecting.value = false
  }
}

async function testPi() {
  const path = form.value.LocalAgentPath.trim()
  if (!path) {
    fb.error(t('settings.aiAssistant.local_agent_no_path'))
    return
  }
  piTesting.value = true
  try {
    const info = await AIAssistService.TestPi(path, form.value.LocalAgentModel.trim())
    piStatus.value = info
    if (info.available) {
      fb.success(t('settings.aiAssistant.local_agent_test_ok'))
      void loadPiModels()
    } else {
      fb.error(
        t('settings.aiAssistant.local_agent_test_failed', {
          message: info.message || t('settings.aiAssistant.local_agent_not_found'),
        }),
      )
    }
  } catch (error) {
    fb.error(String(error))
  } finally {
    piTesting.value = false
  }
}

async function loadPiModels() {
  try {
    piModels.value = await AIAssistService.ListPiModels(form.value.LocalAgentPath.trim())
  } catch {
    // The datalist is a convenience; a hand-typed provider/model still works.
    piModels.value = []
  }
}
</script>

<template>
  <div class="wrap">
    <section class="surface">
      <header class="surface__head">
        <h2>{{ t('settings.aiAssistant.translation_title') }}</h2>
      </header>

      <p class="hint">{{ t('settings.aiAssistant.ai_hint') }}</p>

      <UiFieldRow :label="t('settings.aiAssistant.target_lang')">
        <UiSelect
          :options="targetLangOptions"
          :model-value="form.DefaultTargetLang"
          width="300px"
          @update:model-value="onTargetLang"
        />
      </UiFieldRow>

      <UiAlert
        v-if="isLLMKey(form.TranslationProvider) && llmConfigs.length === 0"
        class="translation-warning"
        tone="warning"
      >
        {{ t('settings.aiAssistant.no_llm') }}
      </UiAlert>

      <UiFieldRow :label="t('settings.aiAssistant.provider')">
        <UiSelect
          :options="translationProviderOptions"
          :model-value="form.TranslationProvider"
          :disabled="translationProviderOptions.length === 0"
          width="300px"
          @update:model-value="onTranslationProvider"
        />
      </UiFieldRow>

      <UiFieldRow
        v-if="form.TranslationProvider !== 'deepl'"
        :label="t('settings.aiAssistant.model')"
      >
        <UiSelect
          :options="translationModelOptions"
          :model-value="form.TranslationModel"
          :disabled="translationModelOptions.length === 0"
          width="300px"
          @update:model-value="onTranslationModel"
        />
      </UiFieldRow>

      <UiFieldRow v-if="form.TranslationProvider === 'deepl'" :label="t('settings.aiAssistant.deepl_key')">
        <UiPasswordInput
          width="300px"
          :value="form.DeepLAuthKey"
          placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
          @input="onDeepLKey"
        />
      </UiFieldRow>

      <UiAlert
        v-if="form.TranslationProvider === 'deepl' && !form.DeepLAuthKey"
        class="translation-warning"
        tone="warning"
      >
        {{ t('settings.aiAssistant.deepl_no_key') }}
      </UiAlert>
    </section>

    <section class="surface surface--spaced">
      <header class="surface__head">
        <h2>{{ t('settings.aiAssistant.summary_title') }}</h2>
      </header>

      <p class="hint">{{ t('settings.aiAssistant.summary_hint') }}</p>

      <UiAlert
        v-if="isLLMKey(form.SummaryProvider) && llmConfigs.length === 0"
        class="translation-warning"
        tone="warning"
      >
        {{ t('settings.aiAssistant.no_llm') }}
      </UiAlert>

      <UiFieldRow :label="t('settings.aiAssistant.provider')">
        <UiSelect
          :options="otherProviderOptions"
          :model-value="form.SummaryProvider"
          :disabled="otherProviderOptions.length === 0"
          width="300px"
          @update:model-value="onSummaryProvider"
        />
      </UiFieldRow>

      <UiFieldRow :label="t('settings.aiAssistant.model')">
        <UiSelect
          :options="summaryModelOptions"
          :model-value="form.SummaryModel"
          :disabled="summaryModelOptions.length === 0"
          width="300px"
          @update:model-value="onSummaryModel"
        />
      </UiFieldRow>
    </section>

    <section class="surface surface--spaced">
      <header class="surface__head">
        <h2>{{ t('settings.aiAssistant.polish_title') }}</h2>
      </header>

      <p class="hint">{{ t('settings.aiAssistant.polish_hint') }}</p>

      <UiAlert
        v-if="isLLMKey(form.PolishProvider) && llmConfigs.length === 0"
        class="translation-warning"
        tone="warning"
      >
        {{ t('settings.aiAssistant.no_llm') }}
      </UiAlert>

      <UiFieldRow :label="t('settings.aiAssistant.provider')">
        <UiSelect
          :options="otherProviderOptions"
          :model-value="form.PolishProvider"
          :disabled="otherProviderOptions.length === 0"
          width="300px"
          @update:model-value="onPolishProvider"
        />
      </UiFieldRow>

      <UiFieldRow :label="t('settings.aiAssistant.model')">
        <UiSelect
          :options="polishModelOptions"
          :model-value="form.PolishModel"
          :disabled="polishModelOptions.length === 0"
          width="300px"
          @update:model-value="onPolishModel"
        />
      </UiFieldRow>
    </section>

    <section class="surface surface--spaced">
      <header class="surface__head">
        <h2>{{ t('settings.aiAssistant.local_agent_title') }}</h2>
      </header>

      <p class="hint">{{ t('settings.aiAssistant.local_agent_hint') }}</p>

      <UiFieldRow
        :label="t('settings.aiAssistant.local_agent_enable')"
        :hint="t('settings.aiAssistant.local_agent_enable_hint')"
      >
        <UiSwitch :checked="form.LocalAgentEnabled" @update:checked="onLocalAgentToggle" />
      </UiFieldRow>

      <template v-if="form.LocalAgentEnabled">
        <div class="row">
          <span class="row__label">{{ t('settings.aiAssistant.local_agent_path') }}</span>
          <input
            v-model="form.LocalAgentPath"
            class="input addr"
            type="text"
            spellcheck="false"
            autocomplete="off"
            :placeholder="t('settings.aiAssistant.local_agent_path_placeholder')"
            :aria-label="t('settings.aiAssistant.local_agent_path')"
            @input="persistNow"
          />
          <BusyButton
            class="btn"
            :label="t('settings.aiAssistant.local_agent_detect')"
            :busy="piDetecting"
            @click="detectPi"
          />
          <BusyButton
            class="btn"
            :label="t('settings.aiAssistant.local_agent_test')"
            :busy="piTesting"
            :disabled="!form.LocalAgentPath.trim()"
            @click="testPi"
          />
        </div>

        <UiFieldRow
          :label="t('settings.aiAssistant.local_agent_model')"
          :hint="t('settings.aiAssistant.local_agent_model_hint')"
        >
          <input
            v-model="form.LocalAgentModel"
            class="input model"
            type="text"
            spellcheck="false"
            autocomplete="off"
            list="pi-model-options"
            :placeholder="t('settings.aiAssistant.local_agent_model_placeholder')"
            :aria-label="t('settings.aiAssistant.local_agent_model')"
            @input="persistNow"
          />
          <datalist id="pi-model-options">
            <option v-for="model in piModels" :key="model" :value="model" />
          </datalist>
        </UiFieldRow>

        <UiAlert
          v-if="piStatus"
          class="pi-status"
          :tone="piStatus.available ? 'success' : 'warning'"
          role="status"
        >
          {{ piStatusText }}
        </UiAlert>
      </template>
    </section>

    <section class="surface surface--spaced">
      <header class="surface__head">
        <h2>{{ t('settings.aiAssistant.confirm_title') }}</h2>
      </header>

      <UiFieldRow
        :label="t('settings.aiAssistant.skip_confirm')"
        :hint="t('settings.aiAssistant.skip_confirm_hint')"
      >
        <UiSwitch
          :checked="preferences.skipAIAssistConfirmation"
          @update:checked="onSkipConfirmationChange"
        />
      </UiFieldRow>
    </section>
  </div>
</template>

<style scoped>
.translation-warning {
  margin: 14px 18px 0;
}
.row {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 18px;
}
.addr {
  flex: 1;
  min-width: 0;
  max-width: 420px;
}
.model {
  width: 300px;
  max-width: 100%;
}
.pi-status {
  margin: 12px 18px 18px;
}
</style>
