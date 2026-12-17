<script setup>
import {
  IconArrowUpRight,
  IconBellRinging,
  IconChartLine,
  IconClipboardCheck,
  IconCode,
  IconGitBranch,
  IconHistory,
  IconPackage,
  IconShieldCheck,
  IconShieldLock,
  IconSparkles,
  IconTerminal2,
  IconWorld,
} from "@tabler/icons-vue";
import { useData, withBase } from "vitepress";
import { computed } from "vue";
import GitHubStarCount from "./GitHubStarCount.vue";

const content = {
  en: {
    homeHref: "/en/",
    docsHref: "/en/guide/",
    pluginsHref: "/en/plugins/",
    installHref: "/en/guide/installation",
    homeLabel: "KubeOsprey home",
    navigationLabel: "Primary navigation",
    skipLabel: "Skip to content",
    starLabel: "View KubeOsprey stars on GitHub",
    nav: {
      docs: "Docs",
      plugins: "Plugins",
      community: "Community",
      github: "GitHub",
    },
    hero: {
      firstLine: "All your clusters.",
      secondLine: "One lightweight workspace.",
      description:
        "KubeOsprey is the lightweight, cloud-native, AI-native open-source Kubernetes workspace for clusters, observability, access control, and AI operations.",
      primaryAction: "Get started",
      secondaryAction: "View on GitHub",
    },
    strengths: [
      { icon: IconCode, label: "Lightweight single binary" },
      { icon: IconWorld, label: "Multi-cluster" },
      { icon: IconSparkles, label: "AI-native" },
      { icon: IconBellRinging, label: "Alert Center" },
      { icon: IconClipboardCheck, label: "Change approval" },
      { icon: IconPackage, label: "Helm" },
      { icon: IconHistory, label: "Audit logs" },
      { icon: IconShieldCheck, label: "RBAC" },
      { icon: IconGitBranch, label: "GitOps friendly" },
    ],
    strengthsLabel: "KubeOsprey strengths",
    platform: {
      title:
        "The lightweight workspace for platform teams—observe, operate, and govern any Kubernetes environment from a single console.",
      description:
        "KubeOsprey brings clusters, workloads, access, and AI together in one fast, extensible interface. Ship with confidence and sleep better at night.",
    },
    features: [
      {
        icon: IconChartLine,
        title: "Observe",
        description:
          "Real-time visibility into clusters, workloads, and performance—with the Alert Center, Health Diagnostics, and Log Center built in.",
        link: "Explore observability",
        href: "/en/guide/monitoring",
      },
      {
        icon: IconTerminal2,
        title: "Operate",
        description:
          "Deploy, troubleshoot, and scale with confidence. Batch image updates, restarts, and scaling across many workloads at once.",
        link: "Explore operations",
        href: "/en/guide/batch-operations",
      },
      {
        icon: IconShieldLock,
        title: "Govern",
        description:
          "Access control, policies, and audit-ready workflows—with change plan approval gates, role expiry, and password policies built in.",
        link: "Explore governance",
        href: "/en/config/rbac-config",
      },
    ],
    proof: {
      eyebrow: "Built for Kubernetes",
      titleFirstLine: "One workspace.",
      titleSecondLine: "All your clusters.",
      description:
        "From cluster health to workloads and events, KubeOsprey gives you the real-time context to move fast and stay safe.",
      link: "Explore the guide",
      imageAlt:
        "KubeOsprey dashboard showing Kubernetes cluster resources and live health signals",
    },
    productDetails: [
      {
        id: "resource-details",
        eyebrow: "Resource details",
        title: "The full story behind every resource.",
        description:
          "Inspect status, configuration, events, conditions, and related workloads in one place. Move from a symptom to the context you need without jumping between tools.",
        image: "/screenshots/deployment-detail.png",
        imageAlt:
          "Kite Kubernetes resource detail page showing workload status, pods, events, related resources, labels, and configuration",
        imageWidth: 3118,
        imageHeight: 2250,
        mediaLeft: true,
      },
      {
        id: "helm-management",
        eyebrow: "Helm management",
        title: "Manage Helm without leaving the workspace.",
        description:
          "Browse charts, manage repositories, and install, upgrade, or review releases alongside the Kubernetes resources they create.",
        image: "/screenshots/helm.png",
        imageAlt:
          "Kite Helm release page showing deployment status, related resources, release history, and configuration",
        imageWidth: 3118,
        imageHeight: 2250,
        mediaLeft: false,
      },
      {
        id: "security-audit",
        eyebrow: "Security & audit",
        title: "Every sensitive action, accounted for.",
        description:
          "Keep access governed with role-based permissions and a clear audit trail of user activity and resource changes across your clusters.",
        image: "/screenshots/audit.png",
        imageAlt:
          "Kite audit log showing operators, Kubernetes resource changes, clusters, status, and reviewable diffs",
        imageWidth: 3118,
        imageHeight: 2250,
        mediaLeft: true,
      },
    ],
  },
  zh: {
    homeHref: "/",
    docsHref: "/guide/",
    pluginsHref: "/plugins/",
    installHref: "/guide/installation",
    homeLabel: "KubeOsprey 首页",
    navigationLabel: "主导航",
    skipLabel: "跳至主要内容",
    starLabel: "在 GitHub 上查看 KubeOsprey 星标数",
    nav: {
      docs: "文档",
      plugins: "插件",
      community: "社区",
      github: "GitHub",
    },
    hero: {
      firstLine: "所有集群。",
      secondLine: "一个轻量工作空间。",
      description:
        "KubeOsprey 是轻量、云原生、AI 原生的开源 Kubernetes 工作空间，将集群管理、可观测性、访问控制和 AI 运维整合在一起。",
      primaryAction: "快速开始",
      secondaryAction: "查看 GitHub",
    },
    strengths: [
      { icon: IconCode, label: "轻量单二进制" },
      { icon: IconWorld, label: "多集群" },
      { icon: IconSparkles, label: "AI 原生" },
      { icon: IconBellRinging, label: "告警中心" },
      { icon: IconClipboardCheck, label: "变更审批" },
      { icon: IconPackage, label: "Helm" },
      { icon: IconHistory, label: "审计日志" },
      { icon: IconShieldCheck, label: "RBAC" },
      { icon: IconGitBranch, label: "GitOps 友好" },
    ],
    strengthsLabel: "KubeOsprey 核心能力",
    platform: {
      title:
        "面向平台团队的轻量工作台——在一个控制台中观察、运维并治理任意 Kubernetes 环境。",
      description:
        "KubeOsprey 将集群、工作负载、权限和 AI 汇聚到快速、可扩展的界面中，让交付更可靠，让日常运维更从容。",
    },
    features: [
      {
        icon: IconChartLine,
        title: "观察",
        description:
          "实时了解集群、工作负载和性能——内置告警中心、健康诊断与日志中心。",
        link: "了解可观测性",
        href: "/guide/monitoring",
      },
      {
        icon: IconTerminal2,
        title: "运维",
        description:
          "批量更新镜像、滚动重启与伸缩，在一个界面中完成 Kubernetes 日常运维的核心工作流。",
        link: "了解运维能力",
        href: "/guide/batch-operations",
      },
      {
        icon: IconShieldLock,
        title: "治理",
        description:
          "访问控制、权限策略、变更计划审批与完整审计记录，保障平台安全与团队协作效率。",
        link: "了解权限治理",
        href: "/config/rbac-config",
      },
    ],
    proof: {
      eyebrow: "为 Kubernetes 而生",
      titleFirstLine: "一个工作空间。",
      titleSecondLine: "管理所有集群。",
      description:
        "从集群健康状态到工作负载与事件，KubeOsprey 提供实时上下文，帮助团队快速且安全地采取行动。",
      link: "浏览使用指南",
      imageAlt: "KubeOsprey 仪表盘展示 Kubernetes 集群资源和实时健康状态",
    },
    productDetails: [
      {
        id: "resource-details",
        eyebrow: "资源详情",
        title: "看清每一个资源的完整上下文。",
        description:
          "在同一处查看状态、配置、事件、条件和相关工作负载，从异常现象直接抵达排障所需的信息。",
        image: "/screenshots/deployment-detail.png",
        imageAlt: "KubeOsprey Kubernetes 资源详情页展示状态、Pod、事件、关联资源、标签和配置",
        imageWidth: 3118,
        imageHeight: 2250,
        mediaLeft: true,
      },
      {
        id: "helm-management",
        eyebrow: "Helm 管理",
        title: "无需离开工作空间即可管理 Helm。",
        description:
          "浏览 Chart、管理仓库，并在其创建的 Kubernetes 资源旁完成 Release 的安装、升级与检查。",
        image: "/screenshots/helm.png",
        imageAlt: "KubeOsprey Helm Release 页面展示部署状态、关联资源、发布历史和配置",
        imageWidth: 3118,
        imageHeight: 2250,
        mediaLeft: false,
      },
      {
        id: "security-audit",
        eyebrow: "安全与审计",
        title: "每一次敏感操作都有据可查。",
        description:
          "通过基于角色的权限和清晰的审计记录，管理用户访问与跨集群资源变更。",
        image: "/screenshots/audit.png",
        imageAlt: "KubeOsprey 审计日志展示操作用户、Kubernetes 资源变更、集群、状态和差异",
        imageWidth: 3118,
        imageHeight: 2250,
        mediaLeft: true,
      },
    ],
  },
};

const { lang } = useData();
const copy = computed(() => {
  const localized = lang.value.startsWith("zh") ? content.zh : content.en;
  return {
    ...localized,
    homeHref: withBase(localized.homeHref),
    docsHref: withBase(localized.docsHref),
    pluginsHref: withBase(localized.pluginsHref),
    installHref: withBase(localized.installHref),
    features: localized.features.map((feature) => ({
      ...feature,
      href: withBase(feature.href),
    })),
  };
});
</script>

<template>
  <div id="top" class="kite-home">
    <a class="skip-link" href="#main-content">{{ copy.skipLabel }}</a>

    <header class="site-header">
      <div class="site-shell site-header__inner">
        <a class="brand" :href="copy.homeHref" :aria-label="copy.homeLabel">
          <img src="/logo.png" alt="" width="32" height="36" />
          <span>KubeOsprey</span>
        </a>

        <nav class="site-nav" :aria-label="copy.navigationLabel">
          <a :href="copy.docsHref">{{ copy.nav.docs }}</a>
          <a :href="copy.pluginsHref">{{ copy.nav.plugins }}</a>
          <a
            class="nav__optional"
            href="https://github.com/fadewalk/kube-osprey/issues"
            target="_blank"
            rel="noreferrer"
          >
            {{ copy.nav.community }}
          </a>
          <a
            href="https://github.com/fadewalk/kube-osprey"
            target="_blank"
            rel="noreferrer"
          >
            {{ copy.nav.github }}
          </a>
          <GitHubStarCount :aria-label="copy.starLabel" />
        </nav>
      </div>
    </header>

    <main id="main-content">
      <section class="site-shell hero" aria-labelledby="hero-heading">
        <div class="hero__copy">
          <h1 id="hero-heading">
            {{ copy.hero.firstLine }}
            <span>{{ copy.hero.secondLine }}</span>
          </h1>
          <p>{{ copy.hero.description }}</p>
          <div class="hero__actions">
            <a class="button button--primary" :href="copy.installHref">
              {{ copy.hero.primaryAction }}
            </a>
            <a
              class="button button--secondary"
              href="https://github.com/fadewalk/kube-osprey"
              target="_blank"
              rel="noreferrer"
            >
              {{ copy.hero.secondaryAction }}
            </a>
          </div>
        </div>

        <div class="hero__visual" aria-hidden="true">
          <img
            src="/assets/cluster-atlas-transparent.svg"
            alt=""
            width="1254"
            height="1254"
            draggable="false"
          />
        </div>
      </section>

      <section class="site-shell strengths" :aria-label="copy.strengthsLabel">
        <div v-for="item in copy.strengths" :key="item.label" class="strength">
          <component
            :is="item.icon"
            aria-hidden="true"
            :size="21"
            :stroke-width="1.5"
          />
          <span>{{ item.label }}</span>
        </div>
      </section>

      <section class="site-shell platform" aria-labelledby="platform-heading">
        <div class="platform__intro">
          <h2 id="platform-heading">{{ copy.platform.title }}</h2>
          <p>{{ copy.platform.description }}</p>
        </div>

        <div class="feature-grid">
          <article
            v-for="feature in copy.features"
            :key="feature.title"
            class="feature"
          >
            <component
              :is="feature.icon"
              class="feature__icon"
              aria-hidden="true"
              :size="44"
              :stroke-width="1.3"
            />
            <h3>{{ feature.title }}</h3>
            <p>{{ feature.description }}</p>
            <a class="arrow-link" :href="feature.href">
              {{ feature.link }}
              <IconArrowUpRight
                aria-hidden="true"
                :size="16"
                :stroke-width="1.6"
              />
            </a>
          </article>
        </div>
      </section>

      <section class="site-shell product-proof" aria-labelledby="proof-heading">
        <div class="product-proof__copy">
          <span class="eyebrow">{{ copy.proof.eyebrow }}</span>
          <h2 id="proof-heading">
            {{ copy.proof.titleFirstLine }}
            <span>{{ copy.proof.titleSecondLine }}</span>
          </h2>
          <p>{{ copy.proof.description }}</p>
          <a class="arrow-link" :href="copy.docsHref">
            {{ copy.proof.link }}
            <IconArrowUpRight
              aria-hidden="true"
              :size="16"
              :stroke-width="1.6"
            />
          </a>
        </div>

        <div class="product-media">
          <img
            src="/screenshots/overview2.png"
            :alt="copy.proof.imageAlt"
            width="3172"
            height="2334"
          />
        </div>
      </section>

      <section
        v-for="detail in copy.productDetails"
        :key="detail.id"
        class="site-shell product-detail"
        :class="{ 'product-detail--media-left': detail.mediaLeft }"
        :aria-labelledby="`${detail.id}-heading`"
      >
        <div class="product-detail__copy">
          <span class="eyebrow">{{ detail.eyebrow }}</span>
          <h2 :id="`${detail.id}-heading`">{{ detail.title }}</h2>
          <p>{{ detail.description }}</p>
        </div>

        <div class="product-detail__media">
          <img
            :src="withBase(detail.image)"
            :alt="detail.imageAlt"
            :width="detail.imageWidth"
            :height="detail.imageHeight"
          />
        </div>
      </section>
    </main>

    <footer class="site-footer">
      <div class="site-shell site-footer__inner">
        <div>
          <img src="/logo.png" alt="" width="32" height="36" />
          <strong>KubeOsprey</strong>
        </div>
        <a
          class="arrow-link"
          href="https://github.com/fadewalk/kube-osprey"
          target="_blank"
          rel="noreferrer"
        >
          GitHub
          <IconArrowUpRight aria-hidden="true" :size="16" :stroke-width="1.6" />
        </a>
      </div>
    </footer>
  </div>
</template>

<style scoped src="./kube-osprey-home.css"></style>
