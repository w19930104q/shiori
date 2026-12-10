<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount, computed, nextTick } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useBookmarksStore } from '@/stores/bookmarks';
import AppLayout from '@/components/layout/AppLayout.vue';
import BookmarkDetailHeader from '@/components/BookmarkDetailHeader.vue';
import { Button } from '@/components/ui';
import { useI18n } from 'vue-i18n';
import type { ModelBookmarkDTO } from '@/client';
import {
  anchorFromSelection,
  applyHighlights,
  normalizeText,
  type Highlight,
} from '@/utils/archiveHighlights';
import {
  createHighlight,
  deleteHighlight,
  fetchHighlights,
  highlightExportUrl,
  updateHighlightStatuses,
} from '@/services/highlights';

const route = useRoute();
const router = useRouter();
const bookmarksStore = useBookmarksStore();
const { t } = useI18n();

const bookmark = ref<ModelBookmarkDTO | null>(null);
const isLoading = ref(true);
const error = ref<string | null>(null);
const iframeRef = ref<HTMLIFrameElement | null>(null);
const highlights = ref<Highlight[]>([]);
const invalidHighlights = ref<Highlight[]>([]);
const actionPending = ref(false);
const highlightError = ref<string | null>(null);
let operationQueue: Promise<void> = Promise.resolve();
let loadedIframeDocument: Document | null = null;

const bookmarkId = computed(() => {
  const id = route.params.id;
  return typeof id === 'string' ? parseInt(id) : null;
});

const hasEbook = computed(() => bookmark.value?.hasEbook ?? false);
const invalidCount = computed(() => invalidHighlights.value.length);

function enqueueOperation(operation: () => Promise<void>): Promise<void> {
  const queued = operationQueue.then(operation, operation);
  operationQueue = queued.then(
    () => undefined,
    () => undefined
  );
  return queued;
}

function iframeDocument(): Document | null {
  return (
    iframeRef.value?.contentDocument ||
    iframeRef.value?.contentWindow?.document ||
    null
  );
}

function injectHighlightStyles(doc: Document): void {
  if (doc.getElementById('shiori-highlight-styles')) {
    return;
  }
  const style = doc.createElement('style');
  style.id = 'shiori-highlight-styles';
  style.textContent = `
    mark.shiori-highlight {
      background: rgba(250, 204, 21, 0.45);
      color: inherit;
      border-radius: 2px;
      padding: 0 1px;
      cursor: pointer;
    }
    mark.shiori-highlight:hover {
      background: rgba(250, 204, 21, 0.75);
    }
  `;
  doc.head.appendChild(style);
}

function resizeIframe(): void {
  const iframe = iframeRef.value;
  const iframeDoc = iframeDocument();
  if (!iframe || !iframeDoc?.body) {
    return;
  }

  const height = Math.max(
    iframeDoc.body.scrollHeight,
    iframeDoc.body.offsetHeight,
    iframeDoc.documentElement.clientHeight,
    iframeDoc.documentElement.scrollHeight,
    iframeDoc.documentElement.offsetHeight
  );
  iframe.style.height = `${height + 20}px`;
}

async function renderHighlights(): Promise<void> {
  const doc = iframeDocument();
  if (!doc?.body || !bookmarkId.value) {
    return;
  }

  const result = await applyHighlights(doc.body, highlights.value);
  invalidHighlights.value = result.invalid;

  const changed = [
    ...result.invalid
      .filter(highlight => highlight.status !== 'invalid')
      .map(highlight => ({
        id: highlight.id,
        status: 'invalid' as const,
      })),
    ...result.active
      .filter(highlight => highlight.status === 'invalid')
      .map(highlight => ({ id: highlight.id, status: 'active' as const })),
  ];

  const invalidIds = new Set(result.invalid.map(highlight => highlight.id));
  highlights.value = highlights.value.map(highlight => ({
    ...highlight,
    status: invalidIds.has(highlight.id) ? 'invalid' : 'active',
  }));

  if (changed.length) {
    const previousHighlights = [...highlights.value];

    updateHighlightStatuses(bookmarkId.value, changed)
      .catch(async err => {
        highlights.value = previousHighlights;
        const currentDocument = iframeDocument();
        if (currentDocument?.body) {
          invalidHighlights.value = (
            await applyHighlights(currentDocument.body, highlights.value)
          ).invalid;
        }
        highlightError.value =
          err instanceof Error
            ? err.message
            : t('bookmarks.highlights.status_failed');
      });
  }

  resizeIframe();
}

async function loadHighlights(): Promise<void> {
  if (!bookmarkId.value) {
    return;
  }

  try {
    highlights.value = await fetchHighlights(bookmarkId.value);
    await nextTick();
    await renderHighlights();
  } catch (err) {
    highlightError.value = err instanceof Error ? err.message : String(err);
  }
}

function onIframeLoad(): void {
  const doc = iframeDocument();
  if (!doc) {
    return;
  }

  if (loadedIframeDocument) {
    loadedIframeDocument.removeEventListener('mouseup', onArchiveMouseUp);
    loadedIframeDocument.removeEventListener('click', onArchiveClick);
  }
  loadedIframeDocument = doc;
  injectHighlightStyles(doc);
  doc.addEventListener('mouseup', onArchiveMouseUp);
  doc.addEventListener('click', onArchiveClick);
  loadHighlights().finally(() => {
    setTimeout(resizeIframe, 100);
  });
}

async function onArchiveMouseUp(): Promise<void> {
  if (actionPending.value || !bookmarkId.value) {
    return;
  }

  const doc = iframeDocument();
  const selection = doc?.getSelection();
  if (!doc || !selection || normalizeText(selection.toString()) === '') {
    return;
  }

  const anchor = await anchorFromSelection(doc.body, selection);
  if (!anchor) {
    highlightError.value = t('bookmarks.highlights.anchor_failed');
    return;
  }

  await enqueueOperation(async () => {
    actionPending.value = true;
    highlightError.value = null;
    try {
      const saved = await createHighlight(bookmarkId.value!, {
        text: anchor.text,
        anchor,
      });
      const existing = highlights.value.findIndex(item => item.id === saved.id);
      if (existing >= 0) {
        highlights.value[existing] = saved;
      } else {
        highlights.value = [...highlights.value, saved];
      }
      selection.removeAllRanges();
      await renderHighlights();
    } catch (err) {
      highlightError.value = err instanceof Error ? err.message : String(err);
    } finally {
      actionPending.value = false;
    }
  });
}

function onArchiveClick(event: MouseEvent): void {
  const target = event.target as HTMLElement | null;
  const mark = target?.closest('mark.shiori-highlight') as HTMLElement | null;
  if (!mark || !bookmarkId.value) {
    return;
  }

  const highlightId = Number(mark.dataset.highlightId);
  if (!highlightId) {
    return;
  }

  confirmRemoveHighlight(highlightId);
}

async function removeHighlight(highlightId: number): Promise<void> {
  if (!bookmarkId.value) {
    return;
  }

  await enqueueOperation(async () => {
    actionPending.value = true;
    highlightError.value = null;
    try {
      await deleteHighlight(bookmarkId.value!, highlightId);
      highlights.value = highlights.value.filter(
        item => item.id !== highlightId
      );
      invalidHighlights.value = invalidHighlights.value.filter(
        item => item.id !== highlightId
      );
      await renderHighlights();
    } catch (err) {
      highlightError.value = err instanceof Error ? err.message : String(err);
    } finally {
      actionPending.value = false;
    }
  });
}

function confirmRemoveHighlight(highlightId: number): void {
  if (!window.confirm(t('bookmarks.highlights.confirm_delete'))) {
    return;
  }
  void removeHighlight(highlightId);
}

async function loadBookmark(): Promise<void> {
  if (!bookmarkId.value) {
    error.value = t('bookmarks.error.invalid_id');
    isLoading.value = false;
    return;
  }

  try {
    isLoading.value = true;
    error.value = null;
    bookmark.value = await bookmarksStore.getBookmark(bookmarkId.value);

    if (!bookmark.value?.hasArchive) {
      error.value = t('bookmarks.error.no_archive');
    }
  } catch (err) {
    console.error('Error loading bookmark:', err);
    error.value = t('bookmarks.error.load_failed');
  } finally {
    isLoading.value = false;
  }
}

function goBack(): void {
  router.back();
}

function goToOriginal(): void {
  if (bookmark.value?.url) {
    window.open(bookmark.value.url, '_blank');
  }
}

function goToContent(): void {
  if (bookmarkId.value) {
    router.push(`/bookmark/${bookmarkId.value}/content`);
  }
}

function downloadEbook(): void {
  if (!bookmarkId.value) {
    return;
  }
  const ebookUrl = `/bookmark/${bookmarkId.value}/ebook`;
  const link = document.createElement('a');
  link.href = ebookUrl;
  link.download = `${bookmark.value?.title || 'bookmark'}.epub`;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
}

function exportHighlights(): void {
  if (!bookmarkId.value) {
    return;
  }
  const link = document.createElement('a');
  link.href = highlightExportUrl(bookmarkId.value);
  link.download = `bookmark-${bookmarkId.value}-highlights.txt`;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
}

onMounted(() => {
  loadBookmark();
});

onBeforeUnmount(() => {
  loadedIframeDocument?.removeEventListener('mouseup', onArchiveMouseUp);
  loadedIframeDocument?.removeEventListener('click', onArchiveClick);
});
</script>

<template>
  <AppLayout>
    <div class="w-full">
      <div v-if="isLoading" class="text-center py-12">
        <div
          class="animate-spin rounded-full h-12 w-12 border-b-2 border-blue-500 mx-auto mb-4"
        ></div>
        <p class="text-gray-600 dark:text-gray-400">
          {{ t('common.loading') }}
        </p>
      </div>

      <div v-else-if="error" class="text-center py-12">
        <p class="text-red-600 dark:text-red-400 text-lg">{{ error }}</p>
        <Button variant="primary" @click="goBack">
          {{ t('common.back') }}
        </Button>
      </div>

      <div v-else-if="bookmark" class="space-y-6">
        <BookmarkDetailHeader
          :bookmark="bookmark"
          :show-download-ebook-button="hasEbook"
          :show-view-content-button="true"
          :show-archive-indicator="true"
          container-class="mx-6"
          @download-ebook="downloadEbook"
          @view-content="goToContent"
          @open-original="goToOriginal"
        />

        <div
          class="mx-6 flex flex-wrap items-center gap-3 rounded-lg border border-blue-100 bg-blue-50 p-4 dark:border-blue-900 dark:bg-blue-950/40"
        >
          <div class="min-w-0 flex-1">
            <p class="font-medium text-gray-900 dark:text-gray-100">
              {{ t('bookmarks.highlights.instruction') }}
            </p>
            <p class="text-sm text-gray-600 dark:text-gray-400">
              {{ t('bookmarks.highlights.delete_instruction') }}
            </p>
          </div>
          <Button
            variant="secondary"
            :disabled="!highlights.length"
            @click="exportHighlights"
          >
            {{ t('bookmarks.highlights.export') }}
            <span class="ml-1">({{ highlights.length }})</span>
          </Button>
        </div>

        <div
          v-if="invalidCount"
          class="mx-6 rounded-lg border border-amber-200 bg-amber-50 p-4 text-amber-900 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200"
        >
          <p class="font-medium">
            {{ t('bookmarks.highlights.invalid_title', { count: invalidCount }) }}
          </p>
          <ul class="mt-2 space-y-2 text-sm">
            <li
              v-for="highlight in invalidHighlights"
              :key="highlight.id"
              class="flex items-start justify-between gap-3"
            >
              <span class="min-w-0 truncate">{{ highlight.text }}</span>
              <Button
                variant="danger"
                size="sm"
                :disabled="actionPending"
                @click="confirmRemoveHighlight(highlight.id)"
              >
                {{ t('common.delete') }}
              </Button>
            </li>
          </ul>
        </div>

        <p
          v-if="highlightError"
          class="mx-6 rounded-lg border border-red-200 bg-red-50 p-3 text-sm text-red-700 dark:border-red-800 dark:bg-red-950/40 dark:text-red-200"
        >
          {{ highlightError }}
        </p>

        <div
          class="bg-white dark:bg-gray-800 rounded-lg shadow-sm overflow-hidden mx-6"
        >
          <div class="min-h-[600px]">
            <iframe
              ref="iframeRef"
              :src="`/bookmark/${bookmarkId}/archive/file/`"
              class="w-full border-0"
              :title="t('bookmarks.archived_content')"
              @load="onIframeLoad"
            ></iframe>
          </div>
        </div>
      </div>
    </div>
  </AppLayout>
</template>
