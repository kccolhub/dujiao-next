import { ref, computed, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '../stores/app'
import { postAPI } from '../api'
import { useLocalized } from './useProduct'
import { usePageSeo } from './usePageSeo'
import { articleLoaded } from '../utils/storefrontAnalytics'

// 文章/公告详情共享逻辑。
export function useBlogDetail() {
  const route = useRoute()
  const { t } = useI18n()
  const appStore = useAppStore()
  const { formatPrice } = useLocalized()

  const loading = ref(true)
  const post = ref<any>(null)
  const relatedProducts = computed<any[]>(() => post.value?.related_products || [])

  const getLocalizedText = (jsonData: any) => {
    if (!jsonData) return ''
    const locale = appStore.locale
    return jsonData[locale] || jsonData['zh-CN'] || jsonData['en-US'] || ''
  }

  const formatDate = (dateString: string) => {
    if (!dateString) return ''
    const date = new Date(dateString)
    return date.toLocaleDateString(appStore.locale, {
      year: 'numeric',
      month: 'long',
      day: 'numeric',
    })
  }

  usePageSeo({
    title: () => post.value ? getLocalizedText(post.value.title) : '',
    description: () => post.value ? getLocalizedText(post.value.summary) : '',
    image: () => post.value?.thumbnail || '',
    canonicalPath: () => `/blog/${(route.params.slug as string) || ''}`,
    type: () => 'article',
  })

  const backLink = computed(() => {
    if (!post.value) return '/blog'
    return post.value.type === 'notice' ? '/notice' : '/blog'
  })

  const backText = computed(() => {
    if (!post.value) return t('blogDetail.backToBlog')
    return post.value.type === 'notice' ? t('blogDetail.backToNotice') : t('blogDetail.backToBlog')
  })

  watch(() => route.name === 'blog-detail' ? route.params.slug : undefined, async (slug, _, onCleanup) => {
    if (typeof slug !== 'string' || !slug) return

    let active = true
    onCleanup(() => { active = false })
    loading.value = true
    try {
      const response = await postAPI.detail(slug)
      if (active && route.name === 'blog-detail' && route.params.slug === slug) {
        post.value = response.data.data || null
        if (post.value?.type === 'blog') articleLoaded(post.value.id)
      }
    } catch (error) {
      if (active) {
        console.error('Failed to load post:', error)
        post.value = null
      }
    } finally {
      if (active) loading.value = false
    }
  }, { immediate: true })

  return {
    loading,
    post,
    relatedProducts,
    getLocalizedText,
    formatDate,
    formatPrice,
    backLink,
    backText,
  }
}
