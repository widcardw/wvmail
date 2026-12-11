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
import type { LLMConfig, LocalAgentInfo } from '#/wvmail/services'
import { llmModels } from '~/composables/llm-models'

const { t } = useI18n()
const fb = useFeedbackStore()
const preferences = usePreferencesStore()

const targetLangOptions = computed(() => [
  { label: t('settings.aiAssistant.language.zh'), value: 'zh-CN' },
  { label: t('settings.aiAssistant.language.en'), value: 'en' },
])

const engineOptions = computed(() => [
  { label: t('settings.aiAssistant.engine.llm'), value: 'llm' },
  { label: t('settings.aiAssistant.engine.deepl'), value: 'deepl' },
])

const llmConfigs = ref<LLMConfig[]>([])
const llmOptions = computed(() => llmConfigs.value.map((c) => ({ label: c.Name, value: c.Name })))

const form = ref({
  DefaultTargetLang: 'zh-CN',
  DefaultEngine: 'llm',
  DeepLAuthKey: '',
  LLMConfigName: '',
  LLMModel: '',
  PolishLLMConfigName: '',
  PolishLLMModel: '',
  LocalAgentEnabled: false,
  LocalAgentPath: '',
  LocalAgentModel: '',
})

const piStatus = ref<LocalAgentInfo | null>(null)
const piModels = ref<string[]>([])
const piDetecting = ref(false)
const piTesting = ref(false)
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

const modelOptions = computed(() =>
  modelListFor(form.value.LLMConfigName).map((model) => ({ label: model, value: model })),
)

const polishModelOptions = computed(() =>
  modelListFor(form.value.PolishLLMConfigName).map((model) => ({ label: model, value: model })),
)

onMounted(async () => {
  try {
    const cfg = await ConfigService.GetConfig()
    if (cfg.TranslationConfig) {
      const targetLang = cfg.TranslationConfig.DefaultTargetLang
      form.value.DefaultTargetLang = targetLang === 'en' ? 'en' : 'zh-CN'
      form.value.DefaultEngine = cfg.TranslationConfig.DefaultEngine || 'llm'
      form.value.DeepLAuthKey = cfg.TranslationConfig.DeepLAuthKey || ''
      form.value.LocalAgentEnabled = cfg.TranslationConfig.LocalAgent?.Enabled === true
      form.value.LocalAgentPath = cfg.TranslationConfig.LocalAgent?.BinaryPath || ''
      form.value.LocalAgentModel = cfg.TranslationConfig.LocalAgent?.Model || ''
    }
    llmConfigs.value = cfg.LLMConfigs || []
    const savedName = cfg.TranslationConfig?.LLMConfigName
    if (savedName && llmConfigs.value.some((c) => c.Name === savedName)) {
      form.value.LLMConfigName = savedName
    } else if (llmConfigs.value.length > 0) {
      form.value.LLMConfigName = llmConfigs.value[0].Name
    }
    // A saved model can disappear when its config is edited, so fall back to the
    // config's own default instead of translating with a stale name.
    const savedModel = cfg.TranslationConfig?.LLMModel || ''
    const models = modelListFor(form.value.LLMConfigName)
    form.value.LLMModel = savedModel && models.includes(savedModel) ? savedModel : (models[0] ?? '')

    const polishName = cfg.TranslationConfig?.PolishLLMConfigName || ''
    if (polishName && llmConfigs.value.some((c) => c.Name === polishName)) {
      form.value.PolishLLMConfigName = polishName
    } else if (llmConfigs.value.length > 0) {
      form.value.PolishLLMConfigName = llmConfigs.value[0].Name
    }
    const polishModel = cfg.TranslationConfig?.PolishLLMModel || ''
    const polishModels = modelListFor(form.value.PolishLLMConfigName)
    form.value.PolishLLMModel =
      polishModel && polishModels.includes(polishModel) ? polishModel : (polishModels[0] ?? '')
  } catch (e) {
    console.error('Failed to load config', e)
  }
  if (form.value.LocalAgentEnabled) void detectPi()
})

const persist = useAutoPersist()

function persistNow() {
  persist.schedule('translation', () => doPersist(), 250)
}
async function doPersist() {
  // Debounced auto-save: only failures toast, success is the visible norm.
  try {
    await ConfigService.SaveTranslationConfig({
      DefaultTargetLang: form.value.DefaultTargetLang,
      DefaultEngine: form.value.DefaultEngine,
      LLMConfigName: form.value.LLMConfigName,
      LLMModel: form.value.LLMModel,
      PolishLLMConfigName: form.value.PolishLLMConfigName,
      PolishLLMModel: form.value.PolishLLMModel,
      DeepLAuthKey: form.value.DeepLAuthKey,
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

function onSelect(key: string, v: string) {
  form.value[key as keyof typeof form.value] = v as never
  persistNow()
}

/** Switching config invalidates the chosen model, which belonged to the old one. */
function onSelectConfig(name: string) {
  form.value.LLMConfigName = name
  form.value.LLMModel = modelListFor(name)[0] ?? ''
  persistNow()
}

function onSelectPolishConfig(name: string) {
  form.value.PolishLLMConfigName = name
  form.value.PolishLLMModel = modelListFor(name)[0] ?? ''
  persistNow()
}

function onSkipConfirmationChange(checked: boolean) {
  void preferences.setSkipAIAssistConfirmation(checked)
}

function onLocalAgentToggle(checked: boolean) {
  form.value.LocalAgentEnabled = checked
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

      <UiAlert
        v-if="llmConfigs.length === 0 && form.DefaultEngine === 'llm' && !form.LocalAgentEnabled"
        class="translation-warning"
        tone="warning"
      >
        {{ t('settings.aiAssistant.no_llm') }}
      </UiAlert>

      <UiFieldRow :label="t('settings.aiAssistant.target_lang')">
        <UiSelect
          :options="targetLangOptions"
          :model-value="form.DefaultTargetLang"
          width="300px"
          @update:model-value="(v) => onSelect('DefaultTargetLang', v)"
        />
      </UiFieldRow>

      <UiFieldRow :label="t('settings.aiAssistant.engine.label')">
        <UiSelect
          :options="engineOptions"
          :model-value="form.DefaultEngine"
          :disabled="form.LocalAgentEnabled"
          width="300px"
          @update:model-value="(v) => onSelect('DefaultEngine', v)"
        />
      </UiFieldRow>

      <template v-if="form.DefaultEngine === 'llm'">
        <UiFieldRow :label="t('settings.aiAssistant.llm_config')">
          <UiSelect
            :options="llmOptions"
            :model-value="form.LLMConfigName"
            :disabled="llmConfigs.length === 0 || form.LocalAgentEnabled"
            width="300px"
            @update:model-value="onSelectConfig"
          />
        </UiFieldRow>

        <UiFieldRow v-if="modelOptions.length > 0" :label="t('settings.aiAssistant.llm_model')">
          <UiSelect
            :options="modelOptions"
            :model-value="form.LLMModel"
            :disabled="form.LocalAgentEnabled"
            width="300px"
            @update:model-value="(v) => onSelect('LLMModel', v)"
          />
        </UiFieldRow>
      </template>

      <template v-else-if="form.DefaultEngine === 'deepl'">
        <UiFieldRow :label="t('settings.aiAssistant.deepl_key')">
          <UiPasswordInput
            width="300px"
            :value="form.DeepLAuthKey"
            placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
            @input="
              (event: Event) => (form.DeepLAuthKey = (event.target as HTMLInputElement).value)
            "
          />
        </UiFieldRow>
      </template>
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
        <h2>{{ t('settings.aiAssistant.polish_title') }}</h2>
      </header>

      <p class="hint">{{ t('settings.aiAssistant.polish_hint') }}</p>

      <UiAlert
        v-if="llmConfigs.length === 0 && !form.LocalAgentEnabled"
        class="translation-warning"
        tone="warning"
      >
        {{ t('settings.aiAssistant.no_llm') }}
      </UiAlert>

      <UiFieldRow :label="t('settings.aiAssistant.llm_config')">
        <UiSelect
          :options="llmOptions"
          :model-value="form.PolishLLMConfigName"
          :disabled="llmConfigs.length === 0 || form.LocalAgentEnabled"
          width="300px"
          @update:model-value="onSelectPolishConfig"
        />
      </UiFieldRow>

      <UiFieldRow v-if="polishModelOptions.length > 0" :label="t('settings.aiAssistant.llm_model')">
        <UiSelect
          :options="polishModelOptions"
          :model-value="form.PolishLLMModel"
          :disabled="form.LocalAgentEnabled"
          width="300px"
          @update:model-value="(v) => onSelect('PolishLLMModel', v)"
        />
      </UiFieldRow>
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
