import { defineConfig } from 'vitepress'

const zhNav = [
  { text: '接入文档', link: '/integration' },
  { text: '公共契约', link: '/contract' },
  { text: '生产部署', link: '/deployment' },
]

const enNav = [
  { text: 'Integration', link: '/en/integration' },
  { text: 'Contract', link: '/en/contract' },
  { text: 'Deployment', link: '/en/deployment' },
]

export default defineConfig({
  base: '/starpay/',
  title: 'Starpay',
  description: 'Starpay 支付网关文档：接入、公共契约与生产部署',
  cleanUrls: true,
  lastUpdated: true,
  srcExclude: ['superpowers/**', 'PAYMENT_GATEWAY_PRD.md', 'v2prd.md'],
  rewrites: {
    'PAYMENT_GATEWAY_INTEGRATION.md': 'integration.md',
    'PUBLIC_CONTRACT.md': 'contract.md',
    'PRODUCTION_DEPLOYMENT.md': 'deployment.md',
  },
  locales: {
    root: {
      label: '简体中文',
      lang: 'zh-CN',
      themeConfig: {
        nav: zhNav,
        sidebar: [
          {
            text: '指南',
            items: zhNav,
          },
        ],
        search: { provider: 'local' },
        footer: {
          message: '基于 Apache License 2.0 发布',
          copyright: 'Copyright © Starpay',
        },
      },
    },
    en: {
      label: 'English',
      lang: 'en',
      link: '/en/',
      themeConfig: {
        nav: enNav,
        sidebar: [
          {
            text: 'Guides',
            items: enNav,
          },
        ],
        search: { provider: 'local' },
        footer: {
          message: 'Released under the Apache License 2.0',
          copyright: 'Copyright © Starpay',
        },
      },
    },
  },
})
