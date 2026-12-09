<template>
  <AppLayout>
    <section aria-labelledby="recharge-amounts" class="mx-auto max-w-7xl">
      <div class="mb-5 flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 id="recharge-amounts" class="text-lg font-semibold text-gray-900 dark:text-white">
            {{ t('liandongRecharge.chooseAmount') }}
          </h2>
          <p class="mt-1 text-sm text-gray-600 dark:text-dark-300">
            {{ t('liandongRecharge.guide') }}
          </p>
        </div>
        <a :href="shopUrl" target="_blank" rel="noopener noreferrer" class="btn btn-secondary gap-2">
          {{ t('liandongRecharge.openShop') }}
          <Icon name="externalLink" size="sm" aria-hidden="true" />
        </a>
      </div>

      <ul class="grid gap-4 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-5">
        <li
          v-for="tier in tiers"
          :key="tier.amount"
          class="flex min-w-0 flex-col overflow-hidden rounded-lg border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-800"
        >
          <div class="flex min-h-32 flex-col justify-between border-b border-gray-200 bg-gray-50 p-4 dark:border-dark-700 dark:bg-dark-900">
            <div class="flex items-center gap-2 text-sm font-medium text-gray-600 dark:text-dark-300">
              <Icon name="creditCard" size="sm" class="shrink-0 text-primary-600 dark:text-primary-400" aria-hidden="true" />
              {{ t('liandongRecharge.balanceLabel') }}
            </div>
            <p class="mt-3 text-3xl font-semibold tabular-nums text-gray-900 dark:text-white">
              ${{ tier.amount }}
            </p>
          </div>
          <div class="flex flex-1 flex-col items-start justify-between gap-3 p-4">
            <p class="text-lg font-semibold tabular-nums text-gray-900 dark:text-white">
              ¥{{ tier.amount }}
            </p>
            <a
              :href="tier.url"
              :aria-label="t('liandongRecharge.buyAmount', { amount: tier.amount })"
              target="_blank"
              rel="noopener noreferrer"
              class="btn btn-primary w-full gap-2 text-center"
            >
              {{ t('liandongRecharge.buy') }}
              <Icon name="externalLink" size="sm" class="shrink-0" aria-hidden="true" />
            </a>
          </div>
        </li>
      </ul>

      <div class="mt-5 flex flex-wrap items-center justify-between gap-3">
        <p class="text-sm text-gray-600 dark:text-dark-300">{{ t('liandongRecharge.stockNote') }}</p>
        <div class="flex flex-wrap items-center gap-2">
          <RouterLink :to="{ name: 'UserOrders' }" class="btn btn-secondary gap-2">
            查看我的订单
          </RouterLink>
          <RouterLink :to="{ name: 'Redeem' }" class="btn btn-secondary gap-2">
            <Icon name="gift" size="sm" aria-hidden="true" />
            {{ t('liandongRecharge.redeem') }}
          </RouterLink>
        </div>
      </div>
    </section>
  </AppLayout>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import AppLayout from '@/components/layout/AppLayout.vue'

const { t } = useI18n()

const shopUrl = 'https://wzyp.cn/shop/7MUKF4YN'
const tiers = [
  { amount: 10, url: 'https://wzyp.cn/item/rclz2o' },
  { amount: 20, url: 'https://wzyp.cn/item/a94zfl' },
  { amount: 50, url: 'https://wzyp.cn/item/ns5er9' },
  { amount: 100, url: 'https://wzyp.cn/item/vg1fnd' },
  { amount: 200, url: 'https://wzyp.cn/item/8tr2rm' }
]
</script>
