export type AIAssistMode = 'translate' | 'summarize'

/** One provider/model choice made in the privacy confirmation dialog. */
export interface AIAssistSelection {
  engine?: 'llm' | 'deepl' | 'pi'
  llmConfigName?: string
  llmModel?: string
}
