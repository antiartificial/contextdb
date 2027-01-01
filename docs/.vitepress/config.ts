import { defineConfig } from 'vitepress'
import { withMermaid } from 'vitepress-plugin-mermaid'

export default withMermaid(
  defineConfig({
    title: 'contextdb',
    description: 'The epistemics layer for AI systems',
    base: '/contextdb/',

    head: [
      ['link', { rel: 'stylesheet', href: 'https://cdnjs.cloudflare.com/ajax/libs/font-awesome/6.5.1/css/all.min.css', integrity: 'sha512-DTOQO9RWCH3ppGqcWaEA1BIZOC6xxalwEsw9c2QQeAIftl+Vegovlnee1c9QX4TctnWMn13TZye+giMm8e2LwA==', crossorigin: 'anonymous' }],
    ],

    themeConfig: {
      logo: undefined,

      nav: [
        { text: 'Quick Start', link: '/quick-start' },
        { text: 'How it works', link: '/how-it-works' },
        { text: 'Examples', link: '/examples' },
        { text: 'API', link: '/api/' },
        { text: 'Releases', link: '/releases/' },
        { text: 'GitHub', link: 'https://github.com/antiartificial/contextdb' },
      ],

      sidebar: {
        '/': [
          {
            text: 'Getting Started',
            items: [
              { text: 'Quick Start', link: '/quick-start' },
              { text: 'How it works', link: '/how-it-works' },
              { text: 'Playground', link: '/playground' },
              { text: 'Examples', link: '/examples' },
              { text: 'Releases', link: '/releases/' },
              { text: 'v2.0.0 Release Notes', link: '/releases/v2.0.0' },
              { text: 'v1.11.0 Release Notes', link: '/releases/v1.11.0' },
              { text: 'v1.10.0 Release Notes', link: '/releases/v1.10.0' },
              { text: 'v1.9.0 Release Notes', link: '/releases/v1.9.0' },
              { text: 'v1.8.0 Release Notes', link: '/releases/v1.8.0' },
              { text: 'v1.7.0 Release Notes', link: '/releases/v1.7.0' },
              { text: 'v1.6.0 Release Notes', link: '/releases/v1.6.0' },
              { text: 'v1.5.0 Release Notes', link: '/releases/v1.5.0' },
              { text: 'v1.4.0 Release Notes', link: '/releases/v1.4.0' },
              { text: 'v1.3.0 Release Notes', link: '/releases/v1.3.0' },
              { text: 'v1.2.0 Release Notes', link: '/releases/v1.2.0' },
              { text: 'v1.1.0 Release Notes', link: '/releases/v1.1.0' },
              { text: 'v1.0.0 Release Notes', link: '/releases/v1.0.0' },
              { text: 'Review worker', link: '/concepts/review-worker' },
              { text: 'Access control', link: '/security/access-control' },
            ]
          },
          {
            text: 'Concepts',
            collapsed: false,
            items: [
              { text: 'Data Modeling', link: '/concepts/data-modeling' },
              { text: 'Scoring Function', link: '/concepts/scoring' },
              { text: 'AI Verification and Ranking', link: '/concepts/ai-verification-and-ranking' },
              { text: 'Bi-Temporal Model', link: '/concepts/temporal' },
              { text: 'Source Credibility', link: '/concepts/credibility' },
              { text: 'Namespace Modes', link: '/concepts/namespaces' },
              { text: 'Memory Types', link: '/concepts/memory-types' },
              { text: 'Conflict Detection', link: '/concepts/conflict-detection' },
              { text: 'RBAC', link: '/concepts/rbac' },
              { text: 'Active Recall (SM-2)', link: '/concepts/sm2' },
              { text: 'Epistemics Layer', link: '/concepts/epistemics' },
            ]
          },
          {
            text: 'Architecture',
            collapsed: false,
            items: [
              { text: 'System Overview', link: '/architecture/overview' },
              { text: 'Write Path', link: '/architecture/write-path' },
              { text: 'Read Path', link: '/architecture/read-path' },
              { text: 'Auto-Embedding', link: '/architecture/embedding' },
              { text: 'Background Workers', link: '/architecture/background-workers' },
            ]
          },
          {
            text: 'API Reference',
            collapsed: false,
            items: [
              { text: 'Go SDK', link: '/api/go-sdk' },
              { text: 'gRPC API', link: '/api/grpc' },
              { text: 'REST API', link: '/api/rest' },
              { text: 'MCP Server', link: '/api/mcp' },
              { text: 'GraphQL API', link: '/api/graphql' },
              { text: 'Published Schemas', link: '/api/schemas' },
              { text: 'Python SDK', link: '/api/python-sdk' },
              { text: 'TypeScript SDK', link: '/api/typescript-sdk' },
              { text: 'Query DSL', link: '/api/dsl' },
            ]
          },
          {
            text: 'Deployment',
            collapsed: true,
            items: [
              { text: 'Embedded Mode', link: '/deployment/embedded' },
              { text: 'Docker', link: '/deployment/docker' },
              { text: 'Operations', link: '/deployment/operations' },
              { text: 'Backup Runbook', link: '/deployment/backup-runbook' },
              { text: 'Published Backup Repair Guard', link: '/deployment/published-backup-repair-guard' },
              { text: 'Ranking Baseline Retention', link: '/deployment/ranking-baseline-retention-cookbook' },
              { text: 'KV Derivation Recipes', link: '/deployment/kv-derivation-recipes' },
              { text: 'Retry Fatigue Cookbook', link: '/deployment/retry-fatigue-cookbook' },
              { text: 'Kubernetes', link: '/deployment/kubernetes' },
            ]
          },
          {
            text: 'Benchmarks',
            link: '/benchmarks',
          },
          {
            text: 'Release Health',
            link: '/release-health',
          },
          {
            text: 'Feature Matrix',
            link: '/feature-matrix',
          },
        ],
      },

      search: {
        provider: 'local',
      },

      socialLinks: [
        { icon: 'github', link: 'https://github.com/antiartificial/contextdb' },
      ],

      footer: {
        message: 'Released under the MIT License.',
        copyright: 'Copyright 2025-2026 Antiartificial',
      },

      outline: {
        level: [2, 3],
      },
    },

    markdown: {
      lineNumbers: true,
    },

    mermaid: {
      theme: 'dark',
    },

    mermaidPlugin: {
      class: 'mermaid',
    },

    vite: {
      build: {
        chunkSizeWarningLimit: 1500,
      },
    },
  })
)
