<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from '~/i18n'
import { useAccountsStore } from '~/stores/accounts'
import { useSearchStore } from '~/stores/search'
import { useTagsStore } from '~/stores/tags'
import { getFolderDisplay } from '~/types/email'
import { folderDisplayOverride } from '~/composables/folder-settings'
import { mailKeyFor, selectedMailKey } from '~/composables/mail-key'
import type { EmailThreadRow } from '~/composables/mail-threads'
import EmailListHeader from './EmailListHeader.vue'
import EmailListItem from './EmailListItem.vue'
import TagFilter from '~/components/tags/TagFilter.vue'
import UiScrollArea from '~/components/ui/UiScrollArea.vue'
import styles from './mail-list.module.css'

const { t, locale } = useI18n()
const accountsStore = useAccountsStore()
const searchStore = useSearchStore()
const tagsStore = useTagsStore()

const loading = computed(() => {
  if (searchStore.searchActive) return searchStore.searchLoading
  if (
    accountsStore.smartFolder === 'starred' &&
    accountsStore.currentTotal === 0 &&
    accountsStore.smartFolderRefreshing
  ) {
    // The first visit has no snapshot to paint, so keep the empty state from
    // flashing while the initial per-account searches run in the background.
    return true
  }
  return accountsStore.isSmartFolder ? accountsStore.smartFolderLoading : accountsStore.loading
})
const refreshing = computed(() =>
  accountsStore.isSmartFolder
    ? accountsStore.smartFolderRefreshing
    : accountsStore.refreshingOpenFolder,
)
const emails = computed(() => accountsStore.currentListRows)
/**
 * Selection is account+folder+UID, not UID alone: aggregate and search views can
 * contain the same UID in several mailboxes, and comparing only the number marked
 * unrelated rows as selected.
 */
const selectedEmailKey = computed(() =>
  selectedMailKey(
    accountsStore.selectedEmailAccountId,
    accountsStore.selectedEmailFolder,
    accountsStore.selectedEmailUid,
  ),
)

function isSelected(email: EmailThreadRow): boolean {
  if (email.thread_id && email.thread_id === accountsStore.selectedThreadId) {
    return true
  }
  return (
    selectedEmailKey.value !== '' &&
    selectedEmailKey.value ===
      mailKeyFor(email, accountsStore.selectedAccountId, accountsStore.selectedFolder)
  )
}

const pageCount = computed(() => {
  const total = accountsStore.currentTotal
  const ps = accountsStore.pageSize
  let pages = total > 0 ? Math.ceil(total / ps) : 1
  // The page on screen is always part of the list. Without this, a denominator
  // derived from the current page's rows fell to 1 on the last page and the
  // pager (rendered only for more than one page) disappeared under the user.
  pages = Math.max(pages, accountsStore.currentPage)
  // Folder pages are conversations, and the count only covers the messages the
  // cache has fetched. The backend's has_more is the one signal that older mail
  // exists, so it must never be hidden behind the cached conversation count.
  if (accountsStore.currentHasMore) {
    pages = Math.max(pages, accountsStore.currentPage + 1)
  }
  return pages
})

const folderDisplay = computed(() => {
  if (accountsStore.isSmartFolder) {
    const labels: Record<string, string> = {
      inbox: t('sidebar.all_inbox'),
      sent: t('sidebar.all_sent'),
      drafts: t('sidebar.all_drafts'),
      starred: t('sidebar.all_starred'),
    }
    return { label: labels[String(accountsStore.smartFolder)] ?? String(accountsStore.smartFolder) }
  }
  if (accountsStore.selectedFolder) {
    const folder = accountsStore.currentFolders.find(
      (candidate) => candidate.name === accountsStore.selectedFolder,
    )
    const automatic = getFolderDisplay(accountsStore.selectedFolder, locale.value, folder?.attrs)
    const override = folderDisplayOverride(
      accountsStore.selectedAccount?.FolderSettings,
      accountsStore.selectedFolder,
    )
    return {
      ...automatic,
      label: override.label ?? automatic.label,
      icon: override.icon ?? automatic.icon,
    }
  }
  if (searchStore.searchActive) return { label: t('search.results') }
  return { label: '', icon: '', rank: 99 }
})

const showHeader = computed(
  () => !!accountsStore.selectedFolder || accountsStore.isSmartFolder || searchStore.searchActive,
)
const showTagFilter = computed(() => showHeader.value && !searchStore.searchActive)
const emptyMessage = computed(() =>
  accountsStore.tagFilterActive ? t('tags.noMatch') : t('mail.noEmails'),
)

onMounted(async () => {
  await tagsStore.loadTags()
  const enabled = new Set(tagsStore.enabledTags.map((tag) => tag.id))
  const next = accountsStore.mailTagFilterIDs.filter((id) => enabled.has(id))
  if (next.length !== accountsStore.mailTagFilterIDs.length) {
    await accountsStore.setMailTagFilterIDs(next)
  }
})

function handleClick(email: EmailThreadRow) {
  const smartF = accountsStore.smartFolder
  if (!smartF && !searchStore.searchActive && email.thread_id && (email.thread_count ?? 1) > 1) {
    const account = accountsStore.selectedAccount
    if (account && accountsStore.selectedFolder) {
      accountsStore.selectThread(account, accountsStore.selectedFolder, email.thread_id, email.uid)
    }
    return
  }
  if ((smartF || searchStore.searchActive) && email.account_id && email.folder_name) {
    const account = accountsStore.accounts.find((a) => a.ID === email.account_id)
    if (account) accountsStore.selectEmail(account, email.folder_name, email.uid)
    return
  }
  const account = accountsStore.selectedAccount
  if (account && accountsStore.selectedFolder) {
    accountsStore.selectEmail(account, accountsStore.selectedFolder, email.uid)
  }
}
</script>

<template>
  <div :class="styles.emailList">
    <EmailListHeader
      v-if="showHeader"
      :label="folderDisplay.label"
      :title="accountsStore.selectedFolder || folderDisplay.label"
      :show-refresh="
        accountsStore.smartFolder === 'starred' ||
        (!accountsStore.isSmartFolder && !searchStore.searchActive)
      "
      :refresh-title="
        accountsStore.smartFolder === 'starred' ? t('mail.refresh.starred') : undefined
      "
      :refreshing="refreshing"
      :page-count="pageCount"
      :total="accountsStore.currentTotal"
      :page-size="accountsStore.pageSize"
      :page="accountsStore.currentPage"
      :has-more="accountsStore.currentHasMore"
      @refresh="
        accountsStore.smartFolder === 'starred'
          ? accountsStore.refreshStarred()
          : accountsStore.forceRefreshEmails()
      "
      @page-change="accountsStore.goToPage"
    >
      <template #after-refresh>
        <TagFilter
          v-if="showTagFilter"
          compact
          :selected="accountsStore.mailTagFilterIDs"
          @change="(ids) => void accountsStore.setMailTagFilterIDs(ids)"
        />
      </template>
    </EmailListHeader>

    <UiScrollArea :class="styles.body">
      <div v-if="loading" :class="styles.spinRow"><span class="spinner" /></div>
      <p v-else-if="emails.length === 0" :class="styles.empty">{{ emptyMessage }}</p>

      <template v-else>
        <EmailListItem
          v-for="email in emails"
          :key="`${email.account_id || accountsStore.selectedAccountId}:${email.folder_name || accountsStore.selectedFolder}:${email.uid}`"
          :email="email"
          :selected="isSelected(email)"
          :smart="accountsStore.isSmartFolder"
          @select="handleClick"
        />
      </template>
    </UiScrollArea>
  </div>
</template>
