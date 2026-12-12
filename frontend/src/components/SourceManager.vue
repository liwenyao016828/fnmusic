<template>
  <PageShell>
    <template #title-extra>
      <span class="rounded-full border border-[var(--ys-border)] bg-black/[0.03] px-2.5 py-0.5 text-[10px] font-medium tracking-[0.02em] text-[var(--ys-text-muted)]">已导入 {{ sources.length }} 个</span>
      <span
        v-if="sourceHealth.cooldownCount.value > 0"
        class="text-[10px] px-2 py-0.5 rounded-full bg-rose-50 text-rose-600 border border-rose-200 font-mono"
        title="处于熔断冷却中的音源数量"
      >熔断 {{ sourceHealth.cooldownCount.value }}</span>
    </template>

    <template #actions>
      <button
        v-if="musicdlPageOpen"
        @click="musicdlPageOpen = false"
        class="px-3 py-1.5 rounded-lg bg-[var(--ys-surface-control)] hover:bg-[var(--ys-surface-hover)] text-xs text-gray-600 flex items-center gap-1.5">
        <ArrowLeft class="w-3.5 h-3.5" />返回音源管理
      </button>
      <div v-else class="flex gap-2">
        <button v-if="sourceHealth.cooldownCount.value > 0" @click="resetAllHealth"
          class="px-3 py-1.5 rounded-lg bg-rose-50 hover:bg-rose-100 text-xs text-rose-600 flex items-center gap-1.5 transition-all"
          title="清除所有音源的熔断冷却状态">
          <ShieldOff class="w-3.5 h-3.5" />
          重置熔断
        </button>
        <button @click="openImportModal"
          class="px-3 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white text-xs font-semibold flex items-center gap-1.5 shadow-sm">
          <Plus class="w-3.5 h-3.5" />导入音源
        </button>
      </div>
    </template>

    <!-- ── musicdl 音源管理子页（v2.1.89）──────────────────────────────
         56 个源挤不进首页的卡片，而且「逐个启用/停用 + 单源检测」跟「导入 LX 脚本」
         是两件事 —— 所以做成音源管理里的一页。 -->
    <MusicDLSourcePanel v-if="musicdlPageOpen" @changed="loadMusicDL" />

    <div v-else class="space-y-3">
      <!-- 操作失败：一句原因 + 「查看日志」入口（替代原来的 alert） -->
      <InlineNotice :text="pageError" />
      <!-- 音源解析测试结果：失败时不显示技术报错，只给结论 + 去哪看 -->
      <InlineNotice :text="testMsg" :tone="testOk ? 'ok' : 'error'" :log-link="!testOk" />

      <!-- 清理结果提示 -->
      <div v-if="cleanupMsg" class="rounded-xl border border-[var(--ys-border)] bg-white px-3.5 py-2.5 text-[11px] text-gray-600">
        {{ cleanupMsg }}
        <button @click="cleanupMsg = ''" class="ml-2 text-gray-500 hover:text-gray-600">关闭</button>
      </div>
      <p v-if="deadCleanupArmed" class="text-[11px] text-rose-700" role="status">将移除 {{ deadCleanupCount }} 个最近连续 {{ deadStreak }} 次测速失败的音源配置；可重新导入，不会删除本地已下载文件。5 秒内再点一次确认。</p>

      <!-- ── 外挂音源（musicdl）：入口行（v2.1.89 起详情在独立子页）──────
           这一行只留状态与入口 —— 56 个源的开关在子页里，首页放不下。
           那句「覆盖 56 个音源……」的介绍收进整行的 title（2026-10-18 用户口径：
           「导航里的每个页面……去掉简介」），不再常驻一行小字。 -->
      <SectionCard
        :icon="Puzzle"
        title="musicdl 外挂音源"
        title-title="覆盖 56 个音源（酷狗 / 酷我 / 咪咕 / B站 / Apple Music / Spotify…），与上面的 LX 脚本是两套独立的东西"
        compact
      >
        <template #actions>
          <span :class="['text-[10px] px-1.5 py-0.5 rounded-full border font-mono shrink-0', musicdlBadge.cls]">{{ musicdlBadge.text }}</span>
          <span v-if="musicdlEnabled" class="shrink-0 font-mono text-[10px] text-gray-500">已启用 {{ musicdlSources.length }} 个源</span>
          <button
            @click="musicdlPageOpen = true"
            class="shrink-0 px-3 py-1.5 rounded-lg bg-[var(--ys-surface-control)] hover:bg-[var(--ys-surface-hover)] text-xs text-gray-600 flex items-center gap-1.5">
            <Settings2 class="w-3.5 h-3.5" />管理音源
          </button>
        </template>
      </SectionCard>

      <section class="border-b border-[var(--ys-border)] px-1 py-3 text-[12px]">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="font-medium">下载音源状态</h2>
          <span class="text-[var(--ys-text-muted)]">当前下载：{{ activeDownloadSource ? coolingSourceLabel(activeDownloadSource) : '暂无' }}</span>
        </div>
        <ul v-if="coolingSources.length" class="mt-2 space-y-1">
          <li v-for="source in coolingSources" :key="source.id" class="flex justify-between gap-2 text-amber-700" :title="source.reason">
            <span class="min-w-0 break-all">{{ coolingSourceLabel(source.id) }}</span>
            <span class="shrink-0 tabular-nums">剩余 {{ source.remainSec }} 秒</span>
          </li>
        </ul>
        <p v-else class="mt-2 text-[var(--ys-text-muted)]">{{ downloadCooldown.enabled ? '暂无音源冷却' : '音源冷却已关闭' }}</p>
      </section>

      <!-- 导入结果条：关掉弹窗也能看到刚才那批音源测成什么样 -->
      <div v-if="importNotice" class="flex items-start justify-between gap-2 rounded-xl border border-emerald-500/25 bg-[var(--ys-accent-soft)] px-3.5 py-2.5 text-[11px] text-[var(--ys-text)]">
        <span class="leading-relaxed">导入结果 · {{ importNotice }}</span>
        <button @click="importNotice = ''" class="shrink-0 text-[var(--ys-accent)] hover:opacity-70">关闭</button>
      </div>

      <!-- 常驻合规与免责声明条 —— **已撤**（2026-10-18 用户口径：「去掉音源管理，免责声明的卡片」）。
           卡片里的条款全文入口搬去了「系统 → 设置 → 关于」那一栏（AppSettings.vue 的 emit），
           首次运行仍会按 disclaimer_accepted 自动弹一次（App.vue 的 openDisclaimer(true)），
           所以撤掉这张卡不会让条款无处可看，只是不再常驻占版面。 -->

      <!--
        协议总览（改任何「音源能力」相关逻辑前先读这块）
        本项目支持两种互补的协议，不是替代关系：
          · 官方协议 —— 后端内置，免脚本，负责 搜索 / 榜单 / 歌单 / 歌词
          · LX 协议  —— 浏览器沙箱执行用户脚本，负责 取直链（页面内播放用）
        2026-10-24 的一条重要变化（用户原话：「音源协议这里也该更新了，我下载歌曲
        可以在后台下了」）：**下载已经不在 LX 协议这条链上了**。批量/单曲下载交给
        NAS 后台队列（pkg/backenddl）执行，取音走 原生平台直链 / 外挂源池 / 服务端
        洛雪宿主，提交完关掉网页也会继续下。所以 LX 协议不再是「下载的前置条件」，
        它只剩「页面内把歌解析成可播放直链」这件事。文案口径见 pkg/protocol。
        数据来自 GET /api/protocols（后端 pkg/protocol），此处只做展示。
      -->
      <SectionCard v-if="visibleProtocols.length" :icon="Layers" title="音源协议" :sub="protocolSummary" compact>

        <!--
          音源协议卡片：**手机也一行两个**（用户 2026-09-30）。
          折叠只藏**文字解释**（说明段 + 备注段）—— 用户 2026-09-30 反馈
          「折叠的时候显示的信息太少了，只需要隐藏文字解释就好了的」：
          所以协议 id / 后端内置还是浏览器沙箱 / 能力标签 / 平台列表 **折叠时也一直显示**，
          只有那两段长文字要点开才出现。
        -->
        <div class="grid grid-cols-2 gap-3">
          <div
            v-for="p in visibleProtocols" :key="p.id"
            class="cursor-pointer rounded-xl border p-3.5 transition-all hover:shadow-[0_2px_8px_rgba(0,0,0,0.05)]"
            :class="p.ready ? 'border-[var(--ys-border)] bg-white' : 'border-[var(--ys-border)] bg-[var(--ys-surface-sunken)]'"
            @click="toggleProtocol(p.id)"
            :title="expandedProtocols.includes(p.id) ? '点击收起' : '点击展开全部信息'"
          >
            <!-- 折叠时也一定可见：名称 + 就绪状态 -->
            <div class="flex items-center gap-1.5">
              <b class="min-w-0 flex-1 truncate text-sm font-medium text-[var(--ys-text)]" :title="p.name">{{ p.name }}</b>
              <span
                class="shrink-0 rounded-full px-2 py-0.5 text-[10px] font-medium"
                :class="p.ready ? 'bg-[var(--ys-accent-soft)] text-[var(--ys-accent)]' : 'bg-black/[0.05] text-[var(--ys-text-aux)]'"
              >{{ p.ready ? '已就绪' : '未就绪' }}</span>
              <ChevronDown
                class="h-3.5 w-3.5 shrink-0 text-gray-500 transition-transform"
                :class="expandedProtocols.includes(p.id) ? 'rotate-180' : ''"
              />
            </div>

            <!-- 协议 id + 执行位置：折叠时也显示（是"这协议在哪跑"的关键信息） -->
            <div class="mt-1.5 flex flex-wrap items-center gap-1.5">
              <span class="rounded bg-white px-1.5 py-0.5 font-mono text-[10px] text-gray-500 border border-[var(--ys-border)]">{{ p.id }}</span>
              <span v-if="p.location === 'backend'" class="rounded bg-blue-50 px-1.5 py-0.5 text-[10px] font-medium text-blue-600">后端内置</span>
              <span v-else class="rounded bg-amber-50 px-1.5 py-0.5 text-[10px] font-medium text-amber-700">浏览器沙箱</span>
            </div>

            <!-- 能力标签：折叠时也显示 -->
            <div class="mt-2 flex flex-wrap gap-1">
              <span
                v-for="c in p.capabilities" :key="c"
                class="rounded-md bg-white px-1.5 py-0.5 font-mono text-[10px] text-gray-500 border border-[var(--ys-border)]"
              >{{ capabilityLabel(c) }}</span>
            </div>

            <!-- 平台列表：折叠时也显示 -->
            <div class="mt-2 flex flex-wrap items-center gap-1 text-[10px] text-gray-500">
              <span>平台：</span>
              <span v-for="pf in p.platforms" :key="pf" class="font-mono">{{ pf }}</span>
              <span v-if="typeof p.source_count === 'number'" class="ml-1">· 已导入 {{ p.source_count }} 个</span>
            </div>

            <!--
              官方协议当前平台（按钮切换）。
              2026-10-18 用户口径：「发现页的平台选择 tx、wy 迁移到音源管理的官方协议中，
              用按钮交互切换」。以前它是发现页 hero 卡里的两个小胶囊，显示的还是裸平台码
              （`wy` / `tx`），看不出是网易云与 QQ 音乐 —— 而它本质是**官方协议的能力配置**
              （后端 pkg/charts 只有这两个平台有完整的榜单/歌单能力），放在这里语义才对。

              状态在 services/officialPlatform.js（模块级单例），所以这里一切，
              「发现音乐 / 榜单」段立刻跟着变，不需要来回传 prop。

              `@click.stop`：整张协议卡是「点击展开/收起」，点平台按钮不该顺手把卡片折叠掉。
            -->
            <div
              v-if="p.id === 'official'"
              class="mt-2.5 border-t border-[var(--ys-border)] pt-2.5"
              @click.stop
            >
              <div class="mb-1.5 flex flex-wrap items-center gap-1 text-[10px] text-gray-500">
                <span>榜单与歌单平台</span>
                <span class="text-gray-300">·</span>
                <span>音源标签同步高亮；下载按已启用渠道查找可用音频</span>
              </div>
              <div class="flex flex-wrap items-center gap-1.5">
                <button
                  v-for="opt in OFFICIAL_PLATFORM_OPTIONS"
                  :key="opt.id"
                  type="button"
                  :title="opt.desc"
                  :aria-pressed="officialPlatform === opt.id"
                  @click="setOfficialPlatform(opt.id)"
                  class="ys-press flex items-center gap-1.5 rounded-[8px] px-2.5 py-1.5 text-[12px] font-medium transition-colors"
                  :class="officialPlatform === opt.id
                    ? 'bg-[var(--ys-text)] text-white'
                    : 'border border-[var(--ys-border)] bg-white text-[var(--ys-text-muted)] hover:bg-black/[0.04] hover:text-[var(--ys-text)]'"
                >
                  <span>{{ opt.icon }}</span><span>{{ opt.name }}</span>
                </button>
              </div>
              <div class="mt-1.5 text-[10px] text-gray-500">{{ activePlatformSourceSummary }}</div>
            </div>

            <!-- ⬇️ 折叠时**唯一**藏起来的东西：两段文字解释 -->
            <template v-if="expandedProtocols.includes(p.id)">
              <p class="mt-2 text-[11px] leading-relaxed text-gray-500">{{ p.description }}</p>
              <p v-if="p.notes" class="mt-2 text-[10px] leading-relaxed text-gray-500">{{ p.notes }}</p>
            </template>
          </div>

          <!--
            ══ 服务端洛雪宿主卡（原 lx 卡的格子）══
            2026-11-01（用户）：「原 lx 自定义的卡片挺好的，内容就替换为落雪宿主就可以了，
            包括开关。整体和旁边的官方协议一样。」—— 不再单独在页面底部放一块，而是**同位置
            换内容**，样式与左边官方协议卡完全一致（圆角边卡、名称 + 就绪徽标、id 徽标行、
            能力标签、平台行、展开说明）。卡片右上角是「开启 / 关闭宿主」开关，当场起停
            服务端 Node 子进程（POST /api/lx/host），不用重启应用。
          -->
          <div
            class="cursor-pointer rounded-xl border p-3.5 transition-all hover:shadow-[0_2px_8px_rgba(0,0,0,0.05)]"
            :class="lxHostReady ? 'border-[var(--ys-border)] bg-white' : 'border-[var(--ys-border)] bg-[var(--ys-surface-sunken)]'"
            @click="lxHostExpanded = !lxHostExpanded"
            :title="lxHostExpanded ? '点击收起' : '点击展开全部信息'"
          >
            <!-- 名称 + 就绪徽标（开关挪到卡片最下方，与官方协议那排按钮对齐） -->
            <div class="flex items-center gap-1.5">
              <b class="min-w-0 flex-1 truncate text-sm font-medium text-[var(--ys-text)]">服务端洛雪宿主</b>
              <span
                class="shrink-0 rounded-full px-2 py-0.5 text-[10px] font-medium"
                :class="lxHostReady
                  ? 'bg-[var(--ys-accent-soft)] text-[var(--ys-accent)]'
                  : 'bg-black/[0.05] text-[var(--ys-text-aux)]'"
              >{{ lxHostLabel }}</span>
              <ChevronDown
                class="h-3.5 w-3.5 shrink-0 text-gray-500 transition-transform"
                :class="lxHostExpanded ? 'rotate-180' : ''"
              />
            </div>

            <!-- id + 执行位置徽标行（与官方协议卡同一排版） -->
            <div class="mt-1.5 flex flex-wrap items-center gap-1.5">
              <span class="rounded bg-white px-1.5 py-0.5 font-mono text-[10px] text-gray-500 border border-[var(--ys-border)]">lx-host</span>
              <span class="rounded bg-blue-50 px-1.5 py-0.5 text-[10px] font-medium text-blue-600">服务端子进程</span>
            </div>

            <!-- 能力标签（与官方协议卡同一排版） -->
            <div class="mt-2 flex flex-wrap gap-1">
              <span class="rounded-md bg-white px-1.5 py-0.5 font-mono text-[10px] text-gray-500 border border-[var(--ys-border)]">取直链</span>
              <span class="rounded-md bg-white px-1.5 py-0.5 font-mono text-[10px] text-gray-500 border border-[var(--ys-border)]">歌词</span>
            </div>

            <!-- 平台 / 脚本行（与官方协议卡同一排版） -->
            <div class="mt-2 flex flex-wrap items-center gap-1 text-[10px] text-gray-500">
              <span>平台：</span>
              <span class="font-mono">wy</span>
              <span class="font-mono">tx</span>
              <span class="font-mono">kg</span>
              <span class="font-mono">kw</span>
              <span class="font-mono">mg</span>
              <span v-if="typeof lxHostScriptCount === 'number'" class="ml-1">· 已导入 {{ lxHostScriptCount }} 个</span>
            </div>

            <!-- 展开后的说明（跟协议卡一致：折叠只藏这两段文字） -->
            <template v-if="lxHostExpanded">
              <p class="mt-2 text-[11px] leading-relaxed text-gray-500">
                可选。平台直链取不到音源时用它再兜一层：跑在服务端的 Node 子进程里，
                用你自己的洛雪音源脚本取链。开启后这里显示「已就绪」。
              </p>
              <p v-if="lxHostDetail" class="mt-2 text-[10px] leading-relaxed" :class="lxHostReady ? 'text-gray-500' : 'text-rose-500'">{{ lxHostDetail }}</p>
              <p v-if="lxHostFailed" class="mt-2 text-[10px] leading-relaxed text-gray-500">
                脚本目录：{{ lxHostDir || '未知' }}
                <button @click.stop="toggleLxHost" class="ml-1 text-[var(--ys-accent)] hover:opacity-70">再试一次</button>
              </p>
            </template>

            <!-- 2026-11-01（用户）：这里显示「下面列表里已开启多少个」，开关也挪到最下方，
                 与官方协议卡那排按钮同尺寸、同一行对齐。
                 `@click.stop`：整张卡是「点击展开/收起」，点开关不该顺手把卡片折叠掉。 -->
            <div class="mt-2 flex flex-wrap items-center gap-1.5" @click.stop>
              <span class="text-[10px] text-gray-500">
                下方列表已开启 <b class="text-[var(--ys-text)]">{{ activeSourceIds.length }}</b> 个
              </span>
              <button
                @click="toggleLxHost"
                :disabled="lxHostSwitching"
                :aria-pressed="lxHostOn"
                title="开启 / 关闭服务端洛雪宿主，立即生效"
                class="ys-press flex items-center gap-1.5 rounded-[8px] px-2.5 py-1.5 text-[12px] font-medium transition-colors disabled:opacity-50"
                :class="lxHostOn
                  ? 'bg-[var(--ys-text)] text-white'
                  : 'border border-[var(--ys-border)] bg-white text-[var(--ys-text-muted)] hover:bg-black/[0.04] hover:text-[var(--ys-text)]'"
              >
                <Loader2 v-if="lxHostSwitching" class="h-3.5 w-3.5 animate-spin" />
                <Power v-else class="h-3.5 w-3.5" />
                <span>{{ lxHostSwitching ? '请稍候' : (lxHostOn ? '已开启 · 点此关闭' : '开启宿主') }}</span>
              </button>
            </div>
          </div>
        </div>
      </SectionCard>

      <!-- ══ 每日成绩单（2026-12-02 用户：记录每天成功率最高的 5 个，梯度位置排序，
                每日自动启动前 5 个音源）══
           成绩来自「每次真实取链探测」，存在服务端账本里：浏览器关着的时候，
           每天到点也照样能按成绩重排启用池。 -->
      <SectionCard :icon="Gauge" title="每日成绩单" sub="按实测成功率给音源排队，每天自动套用前几名" compact
        :data-hl="hlAttr('probe', 'latest')" data-hl-group="probe">
        <!-- ── 第一排：策略 ───────────────────────────────────────────
             2026-12-11 用户：「套用前五个」要能设置数量 —— 数字直接写回服务端配置
             source_daily_top_n（服务端夹在 1..20），4 点重排也按这个数走。 -->
        <div class="mb-1.5 flex flex-wrap items-center gap-1.5">
          <div class="flex items-center gap-1 rounded-[8px] border border-[var(--ys-border)] bg-white px-1.5 py-1">
            <button
              @click="applyDailyTop"
              :disabled="dailyApplying || !dailyStats.recommend.length"
              title="按最新有记录日期的排名整批替换启用池（顺序即取链优先级）"
              class="ys-press flex items-center gap-1 rounded px-1 text-[12px] font-medium transition-colors disabled:opacity-50"
              :class="dailyStats.recommend.length ? 'text-[var(--ys-text)] hover:text-emerald-600' : 'text-[var(--ys-text-muted)]'"
            >
              <Loader2 v-if="dailyApplying" class="h-3.5 w-3.5 animate-spin" />
              <Gauge v-else class="h-3.5 w-3.5" />
              <span>套用前</span>
            </button>
            <input
              v-model.number="dailyTopN"
              type="number"
              min="1"
              max="20"
              step="1"
              @change="commitDailyTopN"
              title="套用 / 每日重排启用几个（1–20）"
              class="w-9 rounded border border-[var(--ys-border)] bg-[var(--ys-surface-sunken)] px-1 py-0.5 text-center font-mono text-[12px] text-[var(--ys-text)] outline-none focus:border-emerald-500/40"
            />
            <span class="text-[12px] text-[var(--ys-text-muted)]">个</span>
          </div>
          <button
            @click="toggleDailyTop"
            role="switch"
            :aria-checked="dailyTopOn"
            :title="`每天服务端 ${dailyTopHour} 点按最近有记录的日期自动重排启用池`"
            class="ys-press flex items-center gap-1.5 rounded-[8px] px-2.5 py-1.5 text-[12px] font-medium transition-colors"
            :class="dailyTopOn
              ? 'bg-[var(--ys-text)] text-white'
              : 'border border-[var(--ys-border)] bg-white text-[var(--ys-text-muted)] hover:bg-black/[0.04] hover:text-[var(--ys-text)]'"
          >
            <Timer class="h-3.5 w-3.5" />
            <span>服务端每天 {{ dailyTopHour }} 点自动重排：{{ dailyTopOn ? '开' : '关' }}</span>
          </button>
          <button
            @click="toggleAutoProbe"
            role="switch"
            :aria-checked="autoProbeOn"
            :title="`服务端自己定时测速：洛雪宿主跑在服务端，不用一直开着页面。关掉只是不让服务端发请求（页面巡检照旧）`"
            class="ys-press flex items-center gap-1.5 rounded-[8px] px-2.5 py-1.5 text-[12px] font-medium transition-colors"
            :class="autoProbeOn
              ? 'bg-[var(--ys-text)] text-white'
              : 'border border-[var(--ys-border)] bg-white text-[var(--ys-text-muted)] hover:bg-black/[0.04] hover:text-[var(--ys-text)]'"
          >
            <Server class="h-3.5 w-3.5" />
            <span>服务端每 {{ autoProbeEvery }} 小时自动测速：{{ autoProbeOn ? '开' : '关' }}</span>
          </button>
          <button
            @click="loadDailyStats"
            title="刷新成绩单与服务端测速状态"
            class="ys-press flex items-center gap-1.5 rounded-[8px] border border-[var(--ys-border)] bg-white px-2.5 py-1.5 text-[12px] text-[var(--ys-text-muted)] transition-colors hover:text-[var(--ys-text)]"
          >
            <RotateCw class="h-3.5 w-3.5" />
            <span>刷新</span>
          </button>
        </div>

        <!-- ── 第二排：手动测试 + 清理失效音源 ────────────────────────
             2026-12-11 用户：「把巡检和测试解析、全部检测都移动到成绩单，入口名称
             改成『手动测试』这类表述」——所以页头只留导入与重置熔断，检测动作全在这里；
             「清理失效音源」也从页头搬进来，并改成主题色按钮。 -->
        <div class="mb-2 flex flex-wrap items-center gap-1.5">
          <span class="shrink-0 text-[11px] font-medium text-[var(--ys-text-muted)]">手动测试</span>
          <button
            @click="probeAllSources"
            :disabled="isPinging || sources.length === 0"
            title="实际发起取链，把每个音源都测一遍（会消耗音源的调用次数）"
            class="ys-press flex items-center gap-1.5 rounded-[8px] border border-[var(--ys-border)] bg-white px-2.5 py-1.5 text-[12px] text-[var(--ys-text-muted)] transition-colors hover:text-[var(--ys-text)] disabled:opacity-50"
          >
            <Gauge :class="['h-3.5 w-3.5 text-emerald-600', isPinging ? 'animate-spin' : '']" />
            <span>{{ isPinging ? `测速中 ${probeDone}/${sources.length}` : '全部音源' }}</span>
          </button>
          <button
            @click="testActiveResolution"
            :disabled="isTesting || !activeSourceId"
            title="对当前激活音源发起一次真实取链测试"
            class="ys-press flex items-center gap-1.5 rounded-[8px] border border-[var(--ys-border)] bg-white px-2.5 py-1.5 text-[12px] text-[var(--ys-text-muted)] transition-colors hover:text-[var(--ys-text)] disabled:opacity-50"
          >
            <PlayCircle :class="['h-3.5 w-3.5 text-blue-500', isTesting ? 'animate-spin' : '']" />
            <span>{{ isTesting ? '测试中…' : '当前音源' }}</span>
          </button>
          <!-- 自动巡检开关（原页头「巡检开/关」）：每轮都是真实取链，
               按次数计费的接口会被消耗，所以保留一键暂停。 -->
          <button
            role="switch"
            :aria-checked="probeSweepEnabled ? 'true' : 'false'"
            @click="toggleProbeSweep"
            :title="probeSweepEnabled
              ? `自动巡检：每小时一轮，每轮最多 ${SWEEP_BUDGET} 个源，所有音源轮流测（会真实取链）。点一下暂停`
              : '自动巡检已暂停：页面不再自动取链。点一下恢复（每小时一轮）'"
            class="ys-press flex items-center gap-1.5 rounded-[8px] border border-[var(--ys-border)] bg-white px-2.5 py-1.5 text-[12px] text-[var(--ys-text-muted)] transition-colors hover:text-[var(--ys-text)]"
          >
            <Timer :class="['h-3.5 w-3.5', probeSweepEnabled ? 'text-emerald-600' : 'text-gray-400']" />
            <span>自动巡检：{{ probeSweepEnabled ? '开' : '关' }}</span>
          </button>

          <span class="ml-auto flex flex-wrap items-center gap-1.5">
            <span class="text-[11px] text-[var(--ys-text-muted)]">连续失败</span>
            <input
              v-model.number="deadStreak"
              type="number"
              min="1"
              max="10"
              step="1"
              @change="commitDeadStreak"
              title="最近连续失败几次算失效（1–10）"
              class="w-9 rounded border border-[var(--ys-border)] bg-[var(--ys-surface-sunken)] px-1 py-0.5 text-center font-mono text-[12px] text-[var(--ys-text)] outline-none focus:border-emerald-500/40"
            />
            <span class="text-[11px] text-[var(--ys-text-muted)]">次判定失效</span>
            <button
              @click="cleanupDeadSources"
              :disabled="cleaning || sources.length === 0"
              class="ys-press flex items-center gap-1.5 rounded-[8px] bg-emerald-600 px-2.5 py-1.5 text-[12px] font-medium text-white transition-colors hover:bg-emerald-700 disabled:opacity-50"
              :title="deadCleanupArmed ? '确认移除这批连续失败的音源' : `按测速记录点判定：最近 ${deadStreak} 次连续失败才算失效，一次性移除`"
            >
              <Trash2 :class="['h-3.5 w-3.5', cleaning ? 'animate-spin' : '']" />
              <span>{{ cleaning ? '清理中…' : deadCleanupArmed ? `确认移除 ${deadCleanupCount} 个？` : '清理失效音源' }}</span>
            </button>
          </span>
        </div>

        <p v-if="!dailyStats.items.length" class="text-[11px] leading-relaxed text-gray-500">
          {{ dailyStatsEmptyText }}
        </p>
        <template v-else>
          <!-- 2026-12-11（用户）：别再用一句「各音源合计成功 x/y 次」带过 ——
               直接给一张近 N 天测速柱状图，左边放累计成功 x/y。 -->
          <div
            v-if="probeDayBars.length"
            class="mb-2 flex items-end gap-3 rounded-[10px] bg-[var(--ys-surface-sunken)] px-2.5 py-2"
          >
            <div class="shrink-0">
              <div class="text-[10px] leading-tight text-gray-500">累计成功 / 测速</div>
              <div class="font-mono text-[15px] font-semibold leading-tight text-[var(--ys-text)]">
                {{ dailyStats.totals?.ok || 0 }}<span class="text-[11px] font-normal text-gray-400">/{{ dailyStats.totals?.samples || 0 }}</span>
              </div>
              <div class="text-[10px] leading-tight text-gray-400">近 {{ probeDayBars.length }} 天逐日</div>
            </div>
            <MiniBars :items="probeDayBars" :height="46" class="min-w-0 flex-1 max-w-[340px]" />
          </div>

          <div class="space-y-1">
            <div
              v-for="row in scoreboardRows"
              :key="row.id"
              class="flex items-center gap-2 text-[11px]"
            >
              <span class="w-4 shrink-0 text-right font-mono text-gray-400">{{ row.rank }}</span>
              <span class="min-w-0 flex-1 truncate" :class="isActive(row.id) ? 'text-[var(--ys-text)]' : 'text-gray-500'" :title="row.name || row.id">
                {{ row.name || row.id }}
              </span>
              <!-- 走势用小图替掉一列数字：每天一个柱，高=当天成功率，颜色跟着 60% 分档 -->
              <MiniTrend
                v-if="trailOf(row).length > 1"
                :points="trailOf(row)"
                :height="15"
                :width="52"
                class="shrink-0"
              />
              <template v-if="row.samples > 0">
                <span class="shrink-0 font-mono" :class="row.rate >= 60 ? 'text-emerald-600' : 'text-rose-500'">{{ row.rate }}%</span>
                <span class="w-11 shrink-0 text-right font-mono text-[10px] text-gray-400" :title="`本期成功 ${row.ok} 次 / 测速 ${row.ok + row.fail} 次`">{{ row.ok }}/{{ row.ok + row.fail }}</span>
              </template>
              <template v-else>
                <!-- 2026-12-11 用户：成绩单不只显示已启用的源，测过的都要在 ——
                     今天没测的用「未测」占位，累计 x/y 照常给，别让行看起来像坏的。 -->
                <span class="shrink-0 rounded bg-[var(--ys-surface-sunken)] px-1 text-[10px] text-gray-500" :title="`今天没有测速记录；最近一次 ${row.last_day || '—'}`">今天未测</span>
                <span class="w-11 shrink-0"></span>
              </template>
              <span class="shrink-0 text-right font-mono text-[11px] font-semibold text-[var(--ys-text)]" :title="`累计成功 ${row.total_ok || 0} 次 / 测速 ${row.total_samples || 0} 次`">累计 {{ row.total_ok || 0 }}/{{ row.total_samples || 0 }}</span>
              <span v-if="isActive(row.id)" class="shrink-0 rounded bg-[var(--ys-surface-sunken)] px-1 text-[10px] text-gray-500">启用中</span>
              <span v-else class="w-10 shrink-0"></span>
            </div>
          </div>
          <!-- 展开 / 收起：默认只显示前一半（至少 5 行），剩下的折起来 -->
          <button
            v-if="scoreboardFoldable"
            @click="scoreboardExpanded = !scoreboardExpanded"
            class="ys-press mt-1.5 flex items-center gap-1 text-[11px] text-[var(--ys-text-muted)] transition-colors hover:text-[var(--ys-text)]"
          >
            <ChevronDown class="h-3 w-3 transition-transform" :class="scoreboardExpanded ? 'rotate-180' : ''" />
            <span>{{ scoreboardExpanded ? '收起' : `展开其余 ${dailyStats.items.length - scoreboardFoldAt} 个` }}</span>
          </button>
        </template>
        <p class="mt-2 text-[10px] leading-relaxed text-gray-500" :title="dailyStatsWindowTitle">
          {{ dailyStatsWindowText }}。成功率是平滑值；「x/y」左边成功次数、右边测速次数，加粗那列是累计（不受 {{ dailyStats.days || 1 }} 天窗口裁剪影响），小竖条是每天的成功率。测过的音源都在，今天没测的标「今天未测」。
        </p>
        <p class="mt-1 text-[10px] leading-relaxed text-gray-500" :title="autoProbeLocalTime">
          {{ autoProbeStatusText }}
        </p>
      </SectionCard>

      <!-- 空状态提示 (纯播放器，0 内置音源) -->
      <!-- ══ 按服务地址接入的音源（服务型：后端直连，不执行第三方 JS）══
           注意：这块必须放在下面 sources 的 v-if/v-else 之前，
           否则会把那一对 v-if/v-else 拆开、让 v-else 挂到这里来。 -->
      <SectionCard v-if="apiSources.length" :icon="Server" title="服务型音源" sub="后端直连，不需要浏览器执行脚本" compact>
        <div class="mb-3 grid grid-cols-2 gap-2">
          <ActionCard
            title="再接入一个"
            hint="后端直连，不需要浏览器执行脚本"
            :icon="Plus"
            icon-class="text-blue-600"
            @click="openImportModal"
          />
          <!-- 说明卡：这句说明没有可点的动作，所以不用 ActionCard（它会渲染成一个按钮，
               点了没反应反而是个坑），只借同一套卡片排版跟动作卡并排 -->
          <div class="rounded-xl border border-dashed border-blue-200 bg-white px-3 py-2.5">
            <b class="block text-[12.5px] font-bold text-gray-700">启用后会用于后台下载</b>
            <span class="mt-0.5 block text-[11px] leading-snug text-gray-500">订阅的歌单有新歌时自动取链落盘，不用开着网页</span>
          </div>
        </div>
        <p v-if="sourceDeleteArm" class="mb-2 text-[11px] text-rose-700" role="status">将移除选中的音源配置；可重新导入，不会删除本地已下载文件。5 秒内再点一次确认。</p>
        <div class="space-y-2">
          <div v-for="a in apiSources" :key="a.id"
               class="flex flex-wrap items-center gap-3 rounded-xl border border-[var(--ys-border)] bg-white px-3.5 py-2.5">
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2">
                <b class="truncate text-[13px] text-gray-800">{{ a.name }}</b>
                <span class="rounded-full bg-blue-50 px-2 py-0.5 text-[10px] font-medium text-blue-600">
                  {{ a.label || a.protocol }}
                </span>
                <span v-if="a.has_token" class="rounded-full bg-[var(--ys-surface-sunken)] px-2 py-0.5 text-[10px] text-gray-500">已配令牌</span>
                <span v-if="!a.enabled" class="rounded-full bg-[var(--ys-surface-sunken)] px-2 py-0.5 text-[10px] text-gray-500">已停用</span>
              </div>
              <p class="mt-0.5 truncate font-mono text-[11px] text-gray-500">{{ a.base_url }}</p>
              <p v-if="a.note" class="mt-0.5 truncate text-[11px] text-emerald-600">{{ a.note }}</p>
            </div>
            <button @click="requestRemoveApiSource(a)"
              class="shrink-0 rounded-lg p-1.5 text-gray-300 transition-colors hover:bg-rose-50 hover:text-rose-500"
              :title="sourceDeleteArm === `api:${a.id}` ? '再次点击确认移除' : '移除该音源'">
              {{ sourceDeleteArm === `api:${a.id}` ? '确认？' : '' }}<Trash2 v-if="sourceDeleteArm !== `api:${a.id}`" class="w-3.5 h-3.5" />
            </button>
          </div>
        </div>
      </SectionCard>

      <div v-if="sources.length === 0" class="flex flex-col items-center justify-center rounded-[var(--ys-radius-block)] border border-dashed border-[var(--ys-border)] bg-white py-14 text-center">
        <div class="mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-[var(--ys-surface-sunken)] text-xl text-gray-500">
          📦
        </div>
        <h3 class="mb-1 text-[13px] font-semibold text-gray-700">还没有导入第三方音源</h3>
        <p class="mb-5 max-w-sm px-4 text-[11px] leading-relaxed text-gray-500">
          官方协议已可用：搜索、榜单、歌单、歌词都不需要音源。<b>下载</b>由 NAS 后台执行
          （提交后关掉网页也会继续下），也不用音源；只有<b>页面内播放</b>需要导入一份
          LX 音源脚本来解析直链。
        </p>
        <button @click="openImportModal"
          class="px-4 py-2 rounded-xl bg-emerald-600 hover:bg-emerald-700 text-white text-xs font-semibold flex items-center gap-1.5 shadow-sm transition-all">
          <Plus class="w-4 h-4" />导入第三方音源
        </button>
      </div>

      <!--
        音源卡片（2026-09-30 重构，用户要求）：
          · **多选**：点卡片 = 启用/停用，可同时启用多个（去掉独立的「启用/当前激活」按钮）；
          · 左图标：未启用 = 耳机；已启用 = 耳机**中间加一个单音符**；
          · 右边只放「测速 / 删除」，测速按钮未测过显示图标、测过显示延迟数字；
          · 平台标签下面一排 10 个小长条 = 最近 10 次测速记录（左旧右新，颜色按延迟分档）。
      -->
      <!-- 音源卡片整行（用户 2026-10-08：「有些就是需要一行一个，卡片内的元素需要完整，比如音源卡片等」）：
           卡片里有 40px 图标 + 名称 + 说明 + 状态徽标，半宽会把说明挤成三行。 -->
      <div v-else class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
        <div v-for="s in sources" :key="s.id"
          :class="[
            'flex items-center gap-3 rounded-[var(--ys-radius-block)] border border-[var(--ys-border)] bg-white p-4 transition-all cursor-pointer hover:shadow-[0_2px_10px_rgba(0,0,0,0.06)]',
            isActive(s.id) ? 'border-transparent ring-2 ring-emerald-500/40' : '',
            !healthOf(s.id).available ? 'opacity-70 border-rose-200' : ''
          ]"
          @click="toggleSource(s.id)"
          :title="isActive(s.id) ? '点击停用这个音源' : '点击启用这个音源（可以同时启用多个）'"
        >
          <!-- 左：耳机；已启用时中间叠一个单音符 -->
          <div class="relative flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border"
               :class="isActive(s.id) ? 'border-emerald-500/25 bg-[var(--ys-accent-soft)]' : 'border-[var(--ys-border)] bg-[var(--ys-surface-sunken)]'">
            <Headphones class="h-6 w-6" :class="isActive(s.id) ? 'text-[var(--ys-accent)]' : 'text-[var(--ys-text-aux)]'" />
            <!-- 位置往右挪一点（用户说偏左）、笔画加粗 -->
            <Music2 v-if="isActive(s.id)" :stroke-width="2.8" class="absolute h-2.5 w-2.5 translate-x-[1.5px] text-[var(--ys-accent)]" />
          </div>

          <!--
            ⚠️ 左列必须 `overflow-hidden`：这是"标签绝不盖住右边按钮"的硬保证。
            2026-09-30 用户反馈过：平台标签会溢出去压住「测速 / 删除」。
          -->
          <div class="min-w-0 flex-1 overflow-hidden">
            <div class="flex items-center gap-1.5 flex-wrap">
              <span class="min-w-0 max-w-full truncate text-sm font-medium text-[var(--ys-text)]" :title="s.name">{{ s.name }}</span>
              <span v-if="s.version" class="text-[10px] px-1.5 py-0.5 rounded bg-[var(--ys-surface-sunken)] text-gray-500 font-mono">v{{ s.version }}</span>
              <span class="text-[10px] px-1.5 py-0.5 rounded bg-amber-50 text-amber-700 border border-amber-200/80 font-medium">第三方</span>
            </div>
            <!-- 平台标签**必须能换行**：音源支持的平台数量不定，不换行就会横向溢出、压在右边按钮上 -->
            <!--
              ⚠️ 这里原来在平台标签左边显示「作者」（`s.author`）。用户 2026-09-30：
              「平台标签左边的应该是开发者名称？比如 local、六音，不用暂时这个」——
              即：**暂时不显示**，等有真正的开发者名（而不是 dev 里的占位「张三」）再说。
              要恢复就把 `<span>{{ s.author }}</span>` + 竖线加回来。
            -->
            <div v-if="getPlatforms(s.id).length" class="mt-1 flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-1 text-xs text-gray-500">
              <span
                v-for="p in getPlatforms(s.id)" :key="p"
                :aria-current="p === officialPlatform ? 'true' : undefined"
                class="shrink-0 rounded px-1.5 py-0.5 text-[10px]"
                :class="p === officialPlatform
                  ? 'border border-[var(--ys-accent)] bg-[var(--ys-accent-soft)] font-medium text-[var(--ys-accent)]'
                  : 'border border-transparent bg-[var(--ys-surface-sunken)] text-gray-500'"
                :title="p === officialPlatform
                  ? `当前浏览平台 · ${platformName(p)}；支持该平台，不代表每首歌都能下载`
                  : `${platformName(p)}（${p}）；下载时按歌曲与实际渠道匹配`"
              >{{ platformName(p) }}</span>
            </div>
            <!-- 健康状态行 -->
            <div class="flex items-center gap-1.5 mt-1.5 text-[10px]">
              <span :class="['px-1.5 py-0.5 rounded font-medium', healthOf(s.id).badgeClass]">
                {{ healthOf(s.id).label }}
              </span>
              <span class="text-gray-500">{{ probeSuccessSummary(probeHistory[s.id]).rateText }}</span>
            </div>
            <!-- 最近 10 次测速记录：小长条（圆角），左旧右新，颜色按延迟分档 -->
            <div class="mt-2 flex items-center gap-1" :title="`最近 10 次真实取链测速（左旧右新）；${probeHistoryPlatform(s.id)}；支持平台不等于歌曲一定可下载`">
              <span
                v-for="d in probeDots(s.id)" :key="d.key"
                class="h-1.5 w-4 rounded-full transition-colors"
                :class="d.cls" :title="d.title"
              ></span>
            </div>
          </div>

          <!-- 右：测速 + 删除（点这里不要触发卡片的启用/停用） -->
          <div class="flex shrink-0 items-center gap-1" @click.stop>
            <button
              @click="probeOne(s.id)" :disabled="probingIds.includes(s.id)"
              class="flex h-7 min-w-[34px] items-center justify-center rounded-lg px-1.5 font-mono text-[11px] transition-colors disabled:opacity-50"
              :class="probeFailed(s.id)
                ? 'bg-rose-50 text-rose-600 hover:bg-rose-100'
                : (measuredLatency(s.id) ? 'bg-[#22c55e]/10 text-[#22c55e] hover:bg-[#22c55e]/20' : 'text-gray-300 hover:bg-[#22c55e]/10 hover:text-[#22c55e]')"
              :title="'真实取链测速（' + s.name + '）'"
            >
              <Loader2 v-if="probingIds.includes(s.id)" class="w-3.5 h-3.5 animate-spin text-[#22c55e]" />
              <span v-else-if="measuredLatency(s.id)">{{ measuredLatency(s.id) }}</span>
              <Gauge v-else class="w-3.5 h-3.5" />
            </button>
            <button v-if="!healthOf(s.id).available" @click="resetHealth(s.id)"
              class="p-1 rounded-lg hover:bg-rose-50 text-rose-400 hover:text-rose-600 transition-colors"
              title="重置该音源的熔断状态">
              <ShieldOff class="w-3.5 h-3.5" />
            </button>
            <button @click="requestDeleteSource(s.id)" class="p-1 rounded-lg hover:bg-red-50 text-gray-300 hover:text-red-400 transition-colors" :title="sourceDeleteArm === `source:${s.id}` ? '再次点击确认删除' : '删除'">{{ sourceDeleteArm === `source:${s.id}` ? '确认？' : '' }}<Trash2 v-if="sourceDeleteArm !== `source:${s.id}`" class="w-3.5 h-3.5" /></button>
          </div>
        </div>
      </div>
    </div>

    <!--
      ⚠️ **必须 Teleport 到 body**（本项目其它弹窗都这么写，这里原来漏了）。
      弹窗挂在滑动页里，而滑轨 `.flex.h-full` 带 `transform: translate3d(...)` ——
      transform 的祖先会成为 `position: fixed` 的**包含块**，于是 fixed 不再相对视口，
      而是相对那条好几页宽的滑轨：实测手机上弹窗被挤到 left:-256px，只能看见一部分。
      Teleport 到 body 后 fixed 才真正相对视口。
    -->
    <Teleport to="body">
    <div v-if="showImportModal" class="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/30 backdrop-blur-sm">
      <!-- max-h + overflow-y-auto：结果块最多 8 条 + 已选文件列表叠起来会超出手机视口，
           而面板原来是 overflow:visible 且没有 max-height —— 超出部分既看不见也滚不到。 -->
      <div
        class="bg-white rounded-2xl max-w-lg w-full p-6 shadow-xl border border-[var(--ys-border)] max-h-[85vh] overflow-y-auto"
        @dragover.prevent
        @drop.prevent="onDrop"
      >
        <div class="flex items-center justify-between mb-4">
          <!-- 简介统一走悬停（2026-10-18 用户口径「去掉简介」），原来那是 h3 下面常驻的一行灰字 -->
          <h3 class="text-base font-bold text-gray-800" title="两种接入方式：导入脚本，或填一个自建服务地址">导入第三方自定义音源</h3>
          <button @click="showImportModal = false" class="text-gray-500 hover:text-gray-600"><X class="w-5 h-5" /></button>
        </div>

        <!-- 接入方式切换 -->
        <div class="mb-3 flex w-max items-center gap-0.5 rounded-[12px] bg-[var(--ys-surface-sunken)] p-1">
          <button
            @click="importMode = 'script'"
            :class="[
              'ys-press rounded-[8px] px-3 py-1.5 text-[12px] font-medium whitespace-nowrap transition-colors',
              importMode === 'script' ? 'bg-white text-[var(--ys-text)] shadow-[0_1px_2px_rgba(0,0,0,0.06)]' : 'text-[var(--ys-text-muted)] hover:text-[var(--ys-text)]'
            ]"
          >导入脚本</button>
          <button
            @click="importMode = 'api'"
            :class="[
              'ys-press rounded-[8px] px-3 py-1.5 text-[12px] font-medium whitespace-nowrap transition-colors',
              importMode === 'api' ? 'bg-white text-[var(--ys-text)] shadow-[0_1px_2px_rgba(0,0,0,0.06)]' : 'text-[var(--ys-text-muted)] hover:text-[var(--ys-text)]'
            ]"
          >按服务地址</button>
        </div>

        <!-- 导入失败：一句原因 + 「查看日志」入口（替代原来的 alert） -->
        <InlineNotice :text="importError" class="mb-3" />

        <!-- ══ 模式一：导入脚本 ══ -->
        <template v-if="importMode === 'script'">
        <div class="p-3 bg-amber-50 rounded-xl border border-amber-200/80 mb-3 text-[11px] text-amber-800 leading-relaxed">
          <strong>怎么用：</strong>把音源脚本的直链粘到下面（每行一个），或直接上传本地 <code class="px-1 rounded bg-white/70">.js</code> 文件 —— 一次最多 50 条。
          本应用不内置任何网络音源，<strong>不导入音源就只能搜索和浏览，不能播放与下载</strong>。
        </div>
        <div class="space-y-3">
          <div>
            <label class="block text-xs font-medium text-gray-600 mb-1">
              脚本网络 URL（每行一个）
            </label>
            <textarea
              v-model="importUrls"
              rows="4"
              placeholder="https://raw.githubusercontent.com/.../source-a.js&#10;https://raw.githubusercontent.com/.../source-b.js"
              class="w-full px-3 py-2 rounded-lg bg-[var(--ys-surface-sunken)] border border-[var(--ys-line-control)] text-gray-800 text-xs font-mono placeholder:text-gray-500 focus:outline-none focus:border-emerald-200 resize-y"
            ></textarea>
            <p class="mt-1 text-[11px] text-gray-500">已识别 {{ pendingUrlCount }} 条链接</p>
          </div>
          <div>
            <label class="block text-xs font-medium text-gray-600 mb-1">或上传本地文件（可多选，也可以直接拖进来）</label>
            <!--
              拖拽落点：**整块**都能接，不只是那个 file input。
              用户会往这块空白里扔文件，只让 input 自己可拖是拦不住的 ——
              更糟的是浏览器默认行为会直接打开被拖进来的文件、离开当前页面。
              dragenter/leave 用计数器抵消子元素冒泡，否则鼠标划过文字就会闪。
            -->
            <div
              data-testid="import-dropzone"
              @dragenter.prevent="onDragEnter"
              @dragover.prevent="onDragOver"
              @drop.prevent.stop="onDrop"
              :class="[
                'rounded-xl border-2 border-dashed p-2 transition-colors',
                isDragging ? 'border-emerald-200 bg-emerald-50/70' : 'border-[var(--ys-border)] bg-white'
              ]"
            >
              <input type="file" accept=".js,.mjs,.cjs" multiple @change="handleFilesPick"
                class="block w-full text-xs text-gray-500 file:mr-3 file:py-1.5 file:px-3 file:rounded-lg file:border-0 file:text-xs file:font-semibold file:bg-emerald-50 file:text-emerald-600 hover:file:bg-emerald-50 cursor-pointer" />
              <p v-if="isDragging" class="mt-2 text-center text-[11px] font-semibold text-emerald-600">
                松手即导入 · .js / .mjs / .cjs 都可以，一次最多 50 个
              </p>
              <p v-else class="mt-1 text-[10px] leading-relaxed text-gray-500">
                把脚本文件拖到这块区域即可（也可以拖一条脚本直链）；手机上没有拖拽，用上面的按钮。
              </p>
              <!-- 从 NAS 直接挑：飞牛上本来就存着脚本，不必先下载到手机/电脑再上传 -->
              <button
                type="button"
                @click="openNasPicker"
                class="mt-2 flex w-full items-center justify-center gap-1.5 rounded-lg border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs font-semibold text-emerald-600 transition-colors hover:bg-emerald-50"
              >
                <Folder class="w-3.5 h-3.5" />从 NAS 选择脚本
              </button>
            </div>
            <!-- 拖进来的东西被拒了要说出来，否则用户以为拖成功了 -->
            <p
              v-if="dropNotice"
              class="mt-1.5 rounded-lg border border-amber-200 bg-amber-50 px-2 py-1.5 text-[11px] leading-relaxed text-amber-800"
            >{{ dropNotice }}</p>
            <!-- 已选文件：本地来的和 NAS 来的都列出来，NAS 的多显示一行来源路径 -->
            <div v-if="pickedFiles.length" class="mt-2 space-y-1">
              <div v-for="f in pickedFiles" :key="f.filename" class="flex items-start gap-1.5 rounded-lg bg-[var(--ys-surface-sunken)] px-2 py-1.5">
                <FileCode class="mt-0.5 w-3 h-3 shrink-0 text-emerald-600" />
                <div class="min-w-0 flex-1">
                  <p class="truncate text-[11px] font-medium text-gray-700" :title="f.filename">{{ f.filename }}</p>
                  <p v-if="f.fromNas" class="truncate font-mono text-[10px] text-gray-500" :title="f.fromNas">NAS：{{ f.fromNas }}</p>
                </div>
                <button type="button" @click="pickedFiles = pickedFiles.filter(x => x.filename !== f.filename)"
                  class="shrink-0 text-gray-300 hover:text-rose-500" title="移除">
                  <X class="w-3 h-3" />
                </button>
              </div>
            </div>
          </div>

          <label class="flex items-start gap-2 cursor-pointer">
            <input v-model="autoTestAfterImport" type="checkbox" class="mt-0.5" />
            <span class="text-[12px] text-gray-600">
              导入后自动测试每个音源
              <span class="block text-[11px] text-gray-500">会真实发起一次取链探测，确认脚本可用；不可用的会标出来</span>
            </span>
          </label>

          <!-- 导入结果 -->
          <div v-if="importReport" id="import-report" class="rounded-lg border border-[var(--ys-border)] bg-[var(--ys-surface-sunken)] px-3 py-2.5 text-[11px] leading-relaxed">
            <p class="font-medium text-gray-700">
              导入完成：成功 {{ importReport.imported }} 个<span v-if="importReport.skipped"> · 跳过 {{ importReport.skipped }} 个（已存在）</span><span v-if="importReport.failed"> · 失败 {{ importReport.failed }} 个</span>
            </p>
            <ul class="mt-1 space-y-0.5 text-gray-500">
              <li v-for="(r, i) in importReport.items.slice(0, 8)" :key="i" class="truncate">
                <span :class="r.status === 'imported' ? 'text-emerald-600' : r.status === 'skipped' ? 'text-gray-500' : 'text-rose-500'">
                  {{ r.status === 'imported' ? '✓' : r.status === 'skipped' ? '·' : '✗' }}
                </span>
                {{ r.name || r.source }}<span v-if="r.reason" class="text-rose-400"> — {{ r.reason }}</span>
              </li>
            </ul>
            <p v-if="importReport.items.length > 8" class="mt-1 text-gray-500">仅显示前 8 条，共 {{ importReport.items.length }} 条</p>

            <!--
              导入后自动测试：进行中 → 终态结论。
              以前这里只有一行「正在逐个测试…（N/M）」，跑完就停在那儿，**没有"测试完成"的结论**，
              用户看到的就是「导入完成后没有提醒」。现在给终态横幅 + 失败项逐个「再测试」。
            -->
            <div v-if="autoTestAfterImport && importTest" class="mt-2 rounded-lg border px-2.5 py-2"
                 :class="importTest.running ? 'border-sky-200 bg-sky-50'
                   : (importTest.fail.length ? 'border-amber-200 bg-amber-50' : 'border-emerald-200 bg-emerald-50')">
              <p v-if="importTest.running" class="text-[11px] font-medium text-sky-800">
                ⏳ 正在测试新导入的音源…（{{ importProbeDone }}/{{ importTest.total }}）
              </p>
              <template v-else>
                <p class="text-[11px] font-semibold" :class="importTest.fail.length ? 'text-amber-900' : 'text-emerald-700'">
                  ✓ 测试完成：{{ importTest.ok.length }} 个可用<template v-if="importTest.enabledCount">（已自动启用）</template><template v-if="importTest.fail.length"> · {{ importTest.fail.length }} 个不可用</template>
                </p>
                <p v-if="!importTest.fail.length" class="mt-0.5 text-[11px] text-emerald-600">
                  已加入启用池，关掉弹窗就能直接用。
                </p>
                <template v-else>
                  <div class="mt-1.5 grid grid-cols-2 gap-2">
                    <ActionCard
                      v-for="it in importTest.fail" :key="it.id"
                      :title="it.name"
                      :hint="it.reason || '上游可能只是抖了一下，点一下重试，通了会自动启用'"
                      :icon="RotateCw"
                      icon-class="text-rose-400"
                      :badge="probingIds.includes(it.id) ? '测试中…' : '再测试'"
                      :disabled="probingIds.includes(it.id)"
                      @click="retestImportItem(it)"
                    />
                    <!-- 失败原因必须写在明面上：只给个名字等于没说，用户只能去日志页翻
                         —— 在卡片里它占 hint 那一行，不能顶掉标题里的音源名 -->
                  </div>
                </template>
              </template>
            </div>
          </div>
        </div>
        </template>

        <!-- ══ 模式二：按服务地址 ══ -->
        <template v-else>
          <div class="p-3 bg-blue-50 rounded-xl border border-blue-200/80 mb-3 text-[11px] text-blue-900/80 leading-relaxed">
            <strong>怎么用：</strong>填上服务地址（需要令牌就一并填上），点「探测」确认能连通即可 —— 协议会自动识别，不用你选。
            适合自建或社区中转服务，<strong>本机和内网地址（如 192.168.x.x、127.0.0.1）都能直接填</strong>。
          </div>
          <div class="space-y-3">
            <div>
              <label class="block text-xs font-medium text-gray-600 mb-1">服务地址</label>
              <input
                v-model="apiBaseUrl"
                type="text"
                placeholder="http://192.168.1.10:8080"
                class="w-full px-3 py-2 rounded-lg bg-[var(--ys-surface-sunken)] border border-[var(--ys-line-control)] text-gray-800 text-xs font-mono placeholder:text-gray-500 focus:outline-none focus:border-emerald-200"
              />
            </div>
            <!-- 窄屏堆成一列：手机上两列各约 165px，地址/令牌这种长文本挤在这宽度里没法看全 -->
            <div class="grid grid-cols-2 gap-3">
              <div>
                <label class="block text-xs font-medium text-gray-600 mb-1">令牌（可选）</label>
                <input
                  v-model="apiToken"
                  type="password"
                  placeholder="留空表示无需鉴权"
                  class="w-full px-3 py-2 rounded-lg bg-[var(--ys-surface-sunken)] border border-[var(--ys-line-control)] text-gray-800 text-xs placeholder:text-gray-500 focus:outline-none focus:border-emerald-200"
                />
              </div>
              <div>
                <label class="block text-xs font-medium text-gray-600 mb-1">名称（可选）</label>
                <input
                  v-model="apiName"
                  type="text"
                  placeholder="默认用服务地址"
                  class="w-full px-3 py-2 rounded-lg bg-[var(--ys-surface-sunken)] border border-[var(--ys-line-control)] text-gray-800 text-xs placeholder:text-gray-500 focus:outline-none focus:border-emerald-200"
                />
              </div>
            </div>

            <!-- 探测 / 接入结果 -->
            <div v-if="apiMsg" class="rounded-lg border px-3 py-2.5 text-[11px] leading-relaxed"
                 :class="apiOk ? 'border-emerald-200 bg-emerald-50 text-emerald-700' : 'border-rose-200 bg-rose-50 text-rose-700'">
              <p class="font-medium">{{ apiOk ? '✓ 接入成功' : '✗ 接入失败' }}</p>
              <p class="mt-0.5 whitespace-pre-wrap">{{ apiMsg }}</p>
            </div>
          </div>
        </template>
        <div class="mt-5 flex justify-end gap-2">
          <button @click="showImportModal = false" class="px-4 py-2 rounded-lg text-xs text-gray-500 hover:bg-[var(--ys-surface-hover)]">关闭</button>

          <button
            v-if="importMode === 'script'"
            @click="submitBatchImport"
            :disabled="isImporting || !hasPendingImport"
            class="px-5 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white font-semibold text-xs shadow-sm disabled:opacity-50"
          >
            {{ isImporting ? '导入中...' : `立即导入${pendingTotal ? `（${pendingTotal} 个）` : ''}` }}
          </button>

          <button
            v-else
            @click="submitApiSource"
            :disabled="isImporting || !apiBaseUrl.trim()"
            class="px-5 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white font-semibold text-xs shadow-sm disabled:opacity-50"
          >
            {{ isImporting ? '探测中...' : '探测并接入' }}
          </button>
        </div>
      </div>
    </div>
    </Teleport>

    <!--
      NAS 脚本选择器。同样 **Teleport 到 body**（滑动页里 fixed 会被滑轨的 transform 当成包含块）。
      只列 .js/.mjs —— 后端 /api/nas/browse?files=1&ext=js,mjs 过滤；正文由 /api/nas/read 读回，
      那条接口有扩展名白名单 + 2MB 上限（见 pkg/nas/readfile.go）。
    -->
    <Teleport to="body">
      <div v-if="nasPicker.show" class="fixed inset-0 z-[60] flex items-center justify-center p-4 bg-black/40 backdrop-blur-sm">
        <div class="flex max-h-[80vh] w-full max-w-lg flex-col rounded-2xl border border-[var(--ys-border)] bg-white p-5 shadow-xl">
          <div class="flex shrink-0 items-start justify-between gap-3">
            <div class="min-w-0">
              <h3 class="text-sm font-bold text-gray-800">从 NAS 选择音源脚本</h3>
              <p class="mt-0.5 text-[11px] text-gray-500">只列 .js / .mjs 文件；可访问范围与「本地音乐」一致</p>
            </div>
            <button @click="nasPicker.show = false" class="shrink-0 text-gray-500 hover:text-gray-600" title="关闭">
              <X class="w-5 h-5" />
            </button>
          </div>

          <!-- 已授权目录切换（v2.1.57）——
               后端 /api/nas/browse 一直在返回 volumes（= AllowedRoots()），之前前端把它丢掉了，
               于是选择器只能看到默认打开的那一个根，其它硬盘进不去。
               2026-10-31：飞牛环境下 AllowedRoots() 只含官方授权目录（不再含 /vol1、/media
               这类存储卷），所以标签从「磁盘」改成「已授权目录」——叫「磁盘」会让人以为
               曲率能看见整块盘。 -->
          <div v-if="nasPicker.volumes.length" class="mt-3 flex shrink-0 flex-wrap items-center gap-1.5">
            <span class="shrink-0 text-[11px] text-gray-500">已授权目录</span>
            <button
              v-for="v in nasPicker.volumes" :key="v"
              @click="loadNasDir(v)"
              :title="v"
              :class="[
                'rounded-lg px-2 py-1 font-mono text-[11px] transition-colors',
                isCurrentVolume(v)
                  ? 'bg-emerald-600 text-white'
                  : 'bg-[var(--ys-surface-control)] text-gray-600 hover:bg-[var(--ys-surface-hover)]'
              ]"
            >{{ v }}</button>
          </div>

          <!-- 当前路径 + 返回上级 -->
          <div class="mt-2 flex shrink-0 items-center gap-2">
            <button
              v-if="nasPicker.parent"
              @click="loadNasDir(nasPicker.parent)"
              class="shrink-0 rounded-lg bg-[var(--ys-surface-control)] px-2 py-1 text-[11px] text-gray-600 hover:bg-[var(--ys-surface-hover)]"
            >← 上级</button>
            <span class="min-w-0 flex-1 truncate font-mono text-[11px] text-gray-500" :title="nasPicker.path">
              {{ nasPicker.path || '（根目录）' }}
            </span>
          </div>

          <div class="mt-2 min-h-0 flex-1 overflow-y-auto rounded-xl border border-[var(--ys-border)]">
            <p v-if="nasPicker.loading" class="px-3 py-6 text-center text-xs text-gray-500">读取中…</p>
            <template v-else>
              <button
                v-for="d in nasPicker.folders" :key="d.path"
                @click="loadNasDir(d.path)"
                class="flex w-full items-center gap-2 border-b border-gray-50 px-3 py-2 text-left transition-colors hover:bg-[var(--ys-surface-hover)]"
              >
                <Folder class="w-3.5 h-3.5 shrink-0 text-amber-500" />
                <span class="min-w-0 flex-1 truncate text-xs text-gray-700">{{ d.name }}</span>
                <span v-if="d.audio_count" class="shrink-0 font-mono text-[10px] text-gray-500">{{ d.audio_count }} 首</span>
              </button>
              <button
                v-for="f in nasPicker.files" :key="f.path"
                @click="pickNasFile(f)"
                class="flex w-full items-center gap-2 border-b border-gray-50 px-3 py-2 text-left transition-colors hover:bg-emerald-50"
              >
                <FileCode class="w-3.5 h-3.5 shrink-0 text-emerald-600" />
                <span class="min-w-0 flex-1 truncate text-xs text-gray-700">{{ f.name }}</span>
                <span class="shrink-0 font-mono text-[10px] text-gray-500">{{ formatBytes(f.size) }}</span>
              </button>
              <p v-if="!nasPicker.folders.length && !nasPicker.files.length" class="px-3 py-8 text-center text-xs text-gray-500">
                这个目录里没有子目录，也没有 .js / .mjs 文件
              </p>
            </template>
          </div>
        </div>
      </div>
    </Teleport>
  </PageShell>
</template>

<script setup>
import { ref, computed, watch, nextTick, onMounted, onUnmounted, onBeforeUnmount } from 'vue'
import { currentView } from '../services/navBus'
import { SourcesAPI, ProtocolAPI, NasAPI, ConfigAPI, BackendDownloadAPI, LxHostAPI } from '../api/client'
import { withBase } from '../services/basePath.js'
import { fmtLocalDateTime, fmtRelativeTime } from '../services/logTime.js'
import { lxRuntime } from '../engine/lx-runtime'
import { sourceHealth } from '../services/sourceHealth'
import { sourceCooling, coolingSourceLabel } from '../services/sourceCooling.js'

const { activeSource: activeDownloadSource, cooling: coolingSources, cooldown: downloadCooldown } = sourceCooling
onMounted(sourceCooling.start)
onUnmounted(sourceCooling.stop)
import {
  Plus, Trash2, X, PlayCircle, ChevronDown, Folder, FileCode,
  Gauge, ShieldOff, Loader2, Layers, Server, RotateCw,
  Headphones, Music2, ArrowLeft, Settings2, Puzzle, Power, Timer
} from 'lucide-vue-next'
import { loadPref, savePref } from '../services/prefs'
import { volumeOf } from '../services/nasView'
import {
  MAX_IMPORT_ITEMS,
  splitScriptNames,
  rejectedText,
  overflowText,
  urlsFromText,
  mergePicked,
} from '../services/sourceImport'
import { isNotReadyError, explainSourceError } from '../engine/source-error'
import { DEAD_STREAK, PROBE_SWEEP_INTERVAL_MS, SWEEP_BUDGET, chooseProbePlatform, isDeadByHistory as isDeadByHistoryOf, probeSuccessSummary, sweepPlan } from '../services/probePlan'
import { platformName } from '../services/libraryFields'
import { hlAttr } from '../services/rowHighlight.js'
import PageShell from './PageShell.vue'
import SectionCard from './SectionCard.vue'
import MiniBars from './MiniBars.vue'
import MiniTrend from './MiniTrend.vue'
import InlineNotice from './InlineNotice.vue'
import ActionCard from './ActionCard.vue'
import MusicDLSourcePanel from './MusicDLSourcePanel.vue'
import { fail, apiError, describeError } from '../services/userMsg'
import { logError, logInfo, logWarn } from '../services/appLog'
// 官方协议在用的平台（模块级单例）：2026-10-18 用户口径把这组按钮从发现页搬到了这里。
import { OFFICIAL_PLATFORM_OPTIONS, officialPlatform, setOfficialPlatform } from '../services/officialPlatform'

const sources = ref([])
/**
 * 启用池（多选激活，用户 2026-09-30）。有序：前面的优先，取链按池内顺序试。
 * `activeSourceId` 保留 = 池首 —— 页面里「一键测试」等旧逻辑只认单值。
 */
const activeSourceIds = ref([])
const activeSourceId = computed(() => activeSourceIds.value[0] || '')

/** 该音源是否在启用池里 */
function isActive(id) { return activeSourceIds.value.includes(id) }

const activePlatformSourceSummary = computed(() => {
  const count = activeSourceIds.value.filter(id => getPlatforms(id).includes(officialPlatform.value)).length
  return `已启用音源中 ${count} 个支持${platformName(officialPlatform.value)}；不限定其他平台，实际以下载结果为准`
})

/** 把池广播给 App（池首 = activeSourceMeta，下游不用改） */
function emitPool() {
  const metas = activeSourceIds.value.map(id => sources.value.find(s => s.id === id)).filter(Boolean)
  emit('pool-changed', { ids: [...activeSourceIds.value], metas })
}

// ── 后台巡检开关 ──
//
// 存「服务端文件优先、localStorage 兜底」的偏好里（prefs.js），多端共享；
// 缺省是**开**（老行为），关掉后页面不再自动发任何取链请求。
const PROBE_SWEEP_KEY = 'source_probe_sweep_enabled'
const probeSweepEnabled = ref(loadPref(PROBE_SWEEP_KEY, '1') !== '0')

// ── 测速记录：每个音源保留最近 10 次（小长条记录点用） ──
const PROBE_HISTORY_MAX = 10
const PROBE_HISTORY_KEY = 'source_probe_history'
function loadProbeHistory() {
  try { return JSON.parse(loadPref(PROBE_HISTORY_KEY, '') || '{}') || {} } catch (_) { return {} }
}
const probeHistory = ref(loadProbeHistory())

/** 记一次测速结果（成功记延迟，失败记 ok:false），只留最近 10 条 */
function recordProbe(id, ok, latencyMs, platform = '') {
  const rec = { ok: !!ok, ms: ok ? Math.round(latencyMs || 0) : 0, t: Date.now(), platform }
  const list = [...(probeHistory.value[id] || []), rec].slice(-PROBE_HISTORY_MAX)
  probeHistory.value = { ...probeHistory.value, [id]: list }
  savePref(PROBE_HISTORY_KEY, JSON.stringify(probeHistory.value))
  reportProbeToServer(id, !!ok)
}

// ── 每日成绩单（2026-12-02 用户：每天每小时测试一次，记录每天成功率最高的 5 个，
// 增加梯度位置排序，每日自动启动前 5 个音源，每日排序）──────────────────────
//
// 分工：**探测在浏览器**（洛雪脚本只能在这里跑），**记账在服务端**（每天要能在
// 没人开浏览器的时候重排）。所以每次探完往 /api/sources/probe/report 报一条。
// 本地那 10 个记录点继续管「小长条」，服务端账本管「今天谁第一」。

/** 待上报的成绩（同源合并成一条，300ms 内的一串探测只发一个请求） */
const pendingProbeReports = new Map()
let probeReportTimer = 0

function flushProbeReports() {
  probeReportTimer = 0
  if (!pendingProbeReports.size) return
  const items = [...pendingProbeReports.entries()].map(([id, v]) => ({ id, ok: v.ok, fail: v.fail }))
  pendingProbeReports.clear()
  SourcesAPI.reportProbe(items)
    .then(() => loadDailyStats())
    .catch(() => {}) // 记账失败不影响界面：下次探测还会再报
}

function reportProbeToServer(id, ok) {
  const cur = pendingProbeReports.get(id) || { ok: 0, fail: 0 }
  if (ok) cur.ok += 1
  else cur.fail += 1
  pendingProbeReports.set(id, cur)
  if (!probeReportTimer) probeReportTimer = setTimeout(flushProbeReports, 300)
}

const dailyStats = ref({ days: 1, items: [], recommend: [], active: [], totals: {}, daily: [] })
const dailyStatsEmptyText = ref('正在读取成绩单…')
// 近 N 天逐日测速总量（柱高=测速次数，颜色按当天成功率分档）—— 2026-12-11 用户要图表。
// 分档与控制台保持一致：≥60 绿、≥40 琥珀、其余玫红，三处图看同一套颜色。
const probeDayBars = computed(() => (Array.isArray(dailyStats.value.daily) ? dailyStats.value.daily : [])
  .map((day) => {
    const samples = Number(day.samples) || 0
    const rate = Number(day.rate) || 0
    return {
      key: day.date,
      value: samples,
      color: rate >= 60 ? 'bg-emerald-500' : rate >= 40 ? 'bg-amber-400' : 'bg-rose-400',
      title: `${day.date} · 成功 ${day.ok || 0}/${samples}（${rate}%）`,
    }
  }))
// 单个音源的逐日成功率走势（成绩单每行的小竖条），数据来自后端 trail。
function trailOf(row) {
  const trail = Array.isArray(row?.trail) ? row.trail : []
  return trail.map((point) => {
    const ok = Number(point.ok) || 0
    const fail = Number(point.fail) || 0
    const samples = ok + fail
    const rate = samples > 0 ? Math.round((ok / samples) * 100) : 0
    return {
      key: point.date,
      value: rate,
      color: rate >= 60 ? 'bg-emerald-500' : rate >= 40 ? 'bg-amber-400' : 'bg-rose-400',
      title: `${point.date} · 成功 ${ok}/${samples}（${rate}%）`,
    }
  })
}
// 2026-12-11 用户：成绩单要能「展开」一半之后的音源 —— 默认先只显示前一半
// （至少 5 行，免得只有两三个源时还留个展开按钮），剩下的折起来。
const scoreboardExpanded = ref(false)
const scoreboardFoldAt = computed(() => Math.max(5, Math.ceil(dailyStats.value.items.length / 2)))
const scoreboardFoldable = computed(() => dailyStats.value.items.length > scoreboardFoldAt.value)
const scoreboardRows = computed(() => (scoreboardExpanded.value
  ? dailyStats.value.items
  : dailyStats.value.items.slice(0, scoreboardFoldAt.value)))
const dailyStatsWindowText = computed(() => {
  const { latestDay, serverToday, serverZone } = dailyStats.value
  const zone = serverZone ? `（${serverZone}）` : ''
  if (!latestDay) return `按服务端日期${zone}统计`
  return `${latestDay === serverToday ? '统计日期' : '最近有记录的日期'} ${latestDay}${zone}`
})
// 成绩单按「服务端日期」切桶。宿主时钟常是 UTC，本地是 +08：本地早上 8 点前，
// 服务端那边还是昨天 —— 不把这件事说清楚，用户会以为「今天的数据不见了」。
const dailyStatsWindowTitle = computed(() => {
  const zone = dailyStats.value.serverZone
  const m = /^UTC([+-])(\d{2}):(\d{2})$/.exec(zone || '')
  if (!m) return '成绩单按服务端日期切分'
  const serverOffset = (m[1] === '-' ? -1 : 1) * (Number(m[2]) + Number(m[3]) / 60)
  const localOffset = -new Date().getTimezoneOffset() / 60
  const diff = localOffset - serverOffset
  if (!diff) return '服务端时区与本地一致，日期按服务端日期切分'
  const hours = Math.abs(diff)
  const text = Number.isInteger(hours) ? `${hours} 小时` : `${hours.toFixed(1)} 小时`
  return diff > 0
    ? `服务端时区为 ${zone}，比本地慢 ${text}：本地凌晨到早上这段时间，成绩单显示的还是服务端「昨天」`
    : `服务端时区为 ${zone}，比本地快 ${text}：成绩单会提前跨到服务端的「明天」`
})
const dailyTopOn = ref(true)
const dailyTopN = ref(5)
const dailyTopHour = ref(4)
const dailyApplying = ref(false)

/**
 * 「套用前 N 个」的数量（2026-12-11 用户要求可设置）。
 *
 * N 有两个消费者，必须写进服务端配置：页面上的「套用」按钮取当前成绩单前 N 个，
 * 服务端 4 点重排也读同一个 `source_daily_top_n`（服务端夹在 1..20）。
 * 只改前端 ref 的话，第二天 4 点又会按旧数量重排。
 */
async function commitDailyTopN() {
  const raw = Math.round(Number(dailyTopN.value) || 0)
  const next = raw >= 1 && raw <= 20 ? raw : 5
  const changed = next !== dailyTopN.value
  dailyTopN.value = next
  if (!changed) return
  try {
    await ConfigAPI.save({ source_daily_top_n: next })
    logInfo('每日重排', `套用数量改为前 ${next} 个`)
    await loadDailyStats()
  } catch (e) {
    logWarn('每日重排', '保存套用数量失败', describeError(e))
  }
}
// 服务端自动测速（2026-12-06 用户：「页面不可能一直挂着啊」）——成绩单不再只靠页面巡检。
const autoProbeOn = ref(true)
const autoProbeEvery = ref(6)
const autoProbeStatus = ref(null)
const autoProbeLocalTime = computed(() => {
  const ms = autoProbeStatus.value?.last_run_at_ms
  return ms > 0 ? `本地时间 ${fmtLocalDateTime(ms)}` : ''
})

const autoProbeStatusText = computed(() => {
  const st = autoProbeStatus.value
  if (!st) return '暂无服务端自动测速状态'
  const when = st.last_run_at_ms > 0
    ? fmtRelativeTime(st.last_run_at_ms, nowTs.value)
    : st.last_run_at ? `${st.last_run_at}（服务端时间）` : ''
  const ok = st.last_ok || 0
  const fail = st.last_fail || 0
  const lastRound = when && ok + fail > 0
    ? `最近完成的一轮 ${when}，共测速 ${ok + fail} 个音源，成功 ${ok} 个，失败 ${fail} 个`
    : '暂无已完成的服务端测速'
  if (st.running) return `服务端正在测速。${lastRound}`
  if (st.last_skipped || (!when && st.last_error)) return `服务端最近一轮因洛雪宿主不可用已跳过。${lastRound}`
  return lastRound
})

let dailyStatsRequest = 0
/** 读取最新日期桶和服务端自动测速状态。 */
async function loadDailyStats() {
  const request = ++dailyStatsRequest
  try {
    const res = await SourcesAPI.probeStats(1, dailyTopN.value)
    if (request !== dailyStatsRequest) return
    const data = res?.data || {}
    dailyStats.value = {
      days: Number(data.days) > 0 ? Number(data.days) : 1,
      items: Array.isArray(data.items) ? data.items : [],
      recommend: Array.isArray(data.recommend) ? data.recommend : [],
      active: Array.isArray(data.active) ? data.active : [],
      latestDay: data.latest_day,
      serverToday: data.server_today,
      serverZone: data.server_zone,
      totals: data.totals && typeof data.totals === 'object' ? data.totals : {},
      daily: Array.isArray(data.daily) ? data.daily : [],
    }
    dailyStatsEmptyText.value = `暂无测速记录。页面巡检每轮最多测 ${SWEEP_BUDGET} 个源（每小时一轮），服务端也按间隔自己测一轮；测过之后这里就会出现排名。`
    // 老后端没有 auto 字段时保留开关和间隔默认值。
    const auto = data.auto || {}
    autoProbeOn.value = auto.enabled !== false
    const every = Number(auto.every_hours)
    autoProbeEvery.value = every > 0 ? every : 6
    autoProbeStatus.value = auto.status || null
  } catch (_) {
    if (request === dailyStatsRequest) dailyStatsEmptyText.value = '暂时无法读取成绩单。'
  }
}

/** 读三个配置项：开关、前几名、几点重排 */
async function loadDailyConfig() {
  try {
    const cfg = await ConfigAPI.get()
    dailyTopOn.value = cfg?.source_daily_top !== false
    const n = Number(cfg?.source_daily_top_n)
    dailyTopN.value = n > 0 ? n : 5
    const h = cfg?.source_daily_top_at
    dailyTopHour.value = h === null || h === undefined || Number.isNaN(Number(h)) ? 4 : Number(h)
  } catch (_) {}
}

/** 按成绩单排名整批替换启用池（顺序即优先级） */
async function applyDailyTop() {
  if (dailyApplying.value) return
  const ids = dailyStats.value.recommend
  if (!ids.length) {
    logWarn('每日重排', '暂无测速成绩可套用')
    return
  }
  dailyApplying.value = true
  try {
    const res = await SourcesAPI.setPool(ids)
    const bad = apiError(res, '套用失败')
    if (bad) {
      logWarn('每日重排', '套用成绩单排名失败', bad)
      return
    }
    const pool = Array.isArray(res.data?.active_source_ids) ? res.data.active_source_ids : ids
    activeSourceIds.value = pool
    for (const id of pool) {
      try { await loadScriptIntoRuntime(id) } catch (_) {}
    }
    emitPool()
    logInfo('每日重排', `已按成绩单排名启用 ${pool.length} 个音源`, pool.join(' > '))
    await loadDailyStats()
  } catch (e) {
    logWarn('每日重排', '套用成绩单排名异常', describeError(e))
  } finally {
    dailyApplying.value = false
  }
}

/** 开 / 关「每天自动重排」——写服务端配置，立刻生效（重排循环每分钟自查一次） */
async function toggleDailyTop() {
  const next = !dailyTopOn.value
  try {
    await ConfigAPI.save({ source_daily_top: next })
    dailyTopOn.value = next
    logInfo('每日重排', next ? `已开启：每天服务端 ${dailyTopHour.value} 点按成绩单重排前 ${dailyTopN.value} 个` : '已关闭自动重排（成绩单照常记录）')
    await loadDailyStats()
  } catch (e) {
    logWarn('每日重排', '保存开关失败', describeError(e))
  }
}

/**
 * 开 / 关「服务端自己定时测速」——写服务端配置，下一分钟就按新值走。
 *
 * 为什么要有这个开关：服务端 7×24 跑，一次探测就是一次真实取链，
 * 聚合型音源是按次数计费的。页面巡检（每小时一轮、每轮最多 6 个）照旧保留，
 * 两者都往同一本账里记，成绩单不会互相打架。
 */
async function toggleAutoProbe() {
  const next = !autoProbeOn.value
  try {
    await ConfigAPI.save({ source_auto_probe: next })
    autoProbeOn.value = next
    logInfo('自动测速', next
      ? `已开启：服务端每 ${autoProbeEvery.value} 小时自己测一轮（不用开着页面）`
      : '已关闭服务端自动测速（只保留页面巡检）')
    await loadDailyStats()
  } catch (e) {
    logWarn('自动测速', '保存开关失败', describeError(e))
  }
}

/**
 * 记录点：**左侧补空**，让"最新一次"永远在最右边。
 *
 * ⚠️ 只有**两种颜色**：成功=绿、失败=红（用户 2026-09-30 明确要求）。
 * 之前按延迟分三档（<400 绿 / <1200 琥珀 / 更高红），结果是"慢但成功"也显示成红色，
 * 用户看到的就是「全是红的」—— 那是把"慢"和"失败"混成了一个颜色。
 *
 * ⚠️ 颜色必须是**写死的**绿/红，不能用 `bg-emerald-*`（用户 2026-10-30：
 * 「音源测试条不要根据全局色彩改变，正常就是绿色，失败就是红色」）。
 * tailwind.config.js 把 `emerald` 整族映射到了主题强调色 CSS 变量（四套主题色），
 * 所以 `bg-emerald-400` 会随主题变蓝/粉/灰。`rose` 是写死的危险红，正好是"失败=红"
 * 要的语义，保留。空位是中性灰（`--ys-surface-sunken`），不参与语义。
 */
function probeHistoryPlatform(id) {
  const platform = [...(probeHistory.value[id] || [])].reverse().find(rec => rec?.platform)?.platform
  return platform ? `最近测速：${platformName(platform)}` : '历史记录未标平台'
}

function probeDots(id) {
  const list = probeHistory.value[id] || []
  const padded = new Array(Math.max(0, PROBE_HISTORY_MAX - list.length)).fill(null).concat(list)
  return padded.map((rec, i) => {
    if (!rec) return { key: 'e' + i, cls: 'bg-[var(--ys-surface-sunken)]', title: '暂无记录' }
    const when = new Date(rec.t).toLocaleTimeString('zh-CN', { hour12: false })
    const platform = rec.platform ? `${platformName(rec.platform)} · ` : ''
    if (!rec.ok) return { key: rec.t, cls: 'bg-rose-400', title: `${when} · ${platform}取链失败` }
    return { key: rec.t, cls: 'bg-[#22c55e]', title: `${when} · ${platform}${rec.ms}ms` }
  })
}

/** 最近一次测速是不是失败（测速按钮要据此变红） */
function probeFailed(id) {
  return measuredLatency(id) === '异常'
}
const latencies = ref({})
const isPinging = ref(false)
const probeDone = ref(0)
const probingIds = ref([])
const isTesting = ref(false)
// 「一键清理失效音源」的状态
const cleaning = ref(false)
const deadCleanupArmed = ref(false)
const sourceDeleteArm = ref('')
let sourceDeleteTimer = 0
function armSourceDelete(id) { sourceDeleteArm.value = String(id); clearTimeout(sourceDeleteTimer); sourceDeleteTimer = setTimeout(() => { sourceDeleteArm.value = '' }, 5000) }
function confirmSourceDelete(id) { if (sourceDeleteArm.value !== String(id)) { armSourceDelete(id); return false } sourceDeleteArm.value = ''; clearTimeout(sourceDeleteTimer); return true }
function requestRemoveApiSource(item) { if (confirmSourceDelete(`api:${item.id}`)) removeApiSource(item) }
function requestDeleteSource(id) { if (confirmSourceDelete(`source:${id}`)) deleteSource(id) }
const deadCleanupCount = ref(0)
/**
 * 「最近 x 次失败」算失效（2026-12-11 用户要求可设）。
 *
 * 原来阈值写死成 `DEAD_STREAK`(3)。有的源本来就时好时坏，3 次连败会误杀；
 * 也有的源一天掉链十几次，3 次太宽松 —— 所以做成页面可调项，存 localStorage
 * （纯前端判据，不进服务端账本）。上限 10 = 本地只留 10 条记录点，再大就没意义了。
 */
const DEAD_STREAK_PREF = 'source_dead_streak'
const deadStreak = ref((() => {
  const n = Math.round(Number(loadPref(DEAD_STREAK_PREF, '')) || 0)
  return n >= 1 && n <= 10 ? n : DEAD_STREAK
})())
function commitDeadStreak() {
  const n = Math.round(Number(deadStreak.value) || 0)
  deadStreak.value = n >= 1 && n <= 10 ? n : DEAD_STREAK
  savePref(DEAD_STREAK_PREF, String(deadStreak.value))
  resetDeadCleanupArm() // 阈值变了，之前算好的那批要重新确认
}
let deadCleanupTimer = 0
function resetDeadCleanupArm() { deadCleanupArmed.value = false; clearTimeout(deadCleanupTimer) }
onBeforeUnmount(() => { clearTimeout(sourceDeleteTimer); clearTimeout(deadCleanupTimer) })
const cleanupMsg = ref('')
const showImportModal = ref(false)
// 批量导入：URL 走多行文本，本地脚本走多选文件
const importUrls = ref('')
const pickedFiles = ref([])          // [{ filename, content }]
const autoTestAfterImport = ref(true)
// 拖拽高亮状态（判定方式见下面的 onDragOver 注释：靠 dragover 心跳，不靠 enter/leave 配对）
const isDragging = ref(false)
let dragHeartbeat = 0
// 拖拽的即时反馈（收下了几个 / 忽略了几个），与提交后的 importReport 分开
const dropNotice = ref('')
const importReport = ref(null)       // { imported, skipped, failed, items }
const importProbeDone = ref(0)       // 导入后自动测试的进度（与「全部检测」的 probeDone 分开）
// 导入后测试的**终态结论**（用户 2026-09-30 要求：导入后要测试 → 自动启用测通的 → 失败的能点「再测试」）
// 形状 { total, ok: [{id,name}], fail: [{id,name}], enabledCount, running }
const importTest = ref(null)
// 关掉弹窗后仍留在页面正文顶部的结论条，避免「导入完没提醒」
const importNotice = ref('')
const isImporting = ref(false)

// ── 从 NAS 选脚本（用户 2026-09-30 要求：上传本地音源增加"nas 上选择"）──
// 只用现有接口：/api/nas/browse?files=1&ext=js,mjs 列目录与脚本，/api/nas/read 读正文。
// 选中的文件塞进 `pickedFiles` —— 与本地文件上传**走同一条导入链路**（含导入后自动测试）。
const nasPicker = ref({ show: false, path: '', parent: '', volumes: [], folders: [], files: [], loading: false })
/** 记住上次浏览/选中的目录 —— 脚本通常都放在同一个地方，别每次都从根目录点起 */
const NAS_SCRIPT_DIR_KEY = 'nas_script_dir'

/**
 * 当前浏览的目录落在哪块盘上（磁盘标签靠它决定高亮哪一个）。
 *
 * 判断逻辑放在 `services/nasView.js`（`volumeOf`）并有单测 —— 这里踩过一次坑：
 * 用 `startsWith` 直接比会让 `/vol10/...` 也算成 `/vol1`，两块盘同时高亮。
 * `volumeOf` 取最长匹配，嵌套根（`/vol1` 与 `/vol1/Music`）时只亮最贴近的那块。
 */
function isCurrentVolume(v) {
  return volumeOf(nasPicker.value.path, nasPicker.value.volumes) === v
}

function formatBytes(n) {
  if (!n) return '0 B'
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

async function loadNasDir(path = '') {
  nasPicker.value = { ...nasPicker.value, loading: true }
  try {
    const res = await NasAPI.browse(path, { files: true, ext: 'js,mjs' })
    const d = res.data || {}
    nasPicker.value = {
      show: true, loading: false,
      path: d.current || path, parent: d.parent || '',
      // 后端每次都返回 volumes（= AllowedRoots()），留着做磁盘切换；
      // 万一某次没带上，沿用上一次的，别把切换条弄没了
      volumes: d.volumes || nasPicker.value.volumes || [],
      folders: d.folders || [], files: d.files || [],
    }
    if (d.current) savePref(NAS_SCRIPT_DIR_KEY, d.current)
  } catch (e) {
    nasPicker.value = { ...nasPicker.value, loading: false }
    pageError.value = fail('浏览 NAS 目录', e)
  }
}

function openNasPicker() {
  nasPicker.value = { show: true, path: '', parent: '', volumes: [], folders: [], files: [], loading: true }
  loadNasDir(loadPref(NAS_SCRIPT_DIR_KEY, '') || '')
}

/** 选中一个 NAS 上的脚本 → 读正文 → 并入待导入列表 */
async function pickNasFile(f) {
  try {
    const res = await NasAPI.readText(f.path)
    const bad = apiError(res, '读取脚本失败')
    if (bad) { pageError.value = bad; logError('从 NAS 选脚本', bad, `path=${f.path}`); return }
    const name = res.data?.name || f.name
    pickedFiles.value = mergePicked(pickedFiles.value, [
      { filename: name, content: res.data?.content || '', fromNas: f.path },
    ])
    nasPicker.value = { ...nasPicker.value, show: false }
  } catch (e) {
    pageError.value = fail('读取 NAS 脚本', e)
  }
}

// ── 按服务地址接入（服务型音源）──
const importMode = ref('script')     // 'script' | 'api'
const apiBaseUrl = ref('')
const apiToken = ref('')
const apiName = ref('')
const apiMsg = ref('')
const apiOk = ref(false)

/** 页面级失败提示（替代原来的 alert） */
const pageError = ref('')
/** 导入弹窗内的失败提示 */
const importError = ref('')
/** 音源解析测试结果 */
const testMsg = ref('')
const testOk = ref(false)
const apiSources = ref([])           // 已接入的 API 音源

/** 待导入的 URL 条数（去掉空行与注释行） */
const pendingUrlCount = computed(() =>
  importUrls.value.split('\n').map(s => s.trim()).filter(s => s && !s.startsWith('#')).length,
)
const pendingTotal = computed(() => pendingUrlCount.value + pickedFiles.value.length)
const hasPendingImport = computed(() => pendingTotal.value > 0)
const emit = defineEmits(['source-changed', 'open-disclaimer'])

// ── 音源协议（官方协议 / LX 协议）──
// 由后端 GET /api/protocols 提供，前端只展示，不在本地硬编码能力表。
const protocols = ref([])
const protocolSummary = ref('')

/**
 * 音源协议卡片列表里，**LX 卡位换成了「服务端洛雪宿主」**。
 *
 * 2026-11-01（用户）：「原 lx 自定义的卡片挺好的，内容就替换为落雪宿主就可以了，
 * 包括开关。整体和旁边的官方协议一样。」——所以不是删掉那张卡，而是**同位置换内容**：
 * 一张与官方协议并排的卡，讲「取直链」这件事，但主语从「浏览器沙箱跑用户脚本」
 * 换成「服务端洛雪宿主」（同一批脚本、同一个开关）。
 *
 * 这里滤掉 lx 卡（它由模板里的宿主卡顶上），后端 /api/protocols 仍返回 lx，
 * 后端语义不变，只是界面不再单列两遍同一件事。
 */
const visibleProtocols = computed(() => protocols.value.filter(p => p.id !== 'lx'))

/**
 * 音源协议卡片的展开状态。
 * 用户 2026-09-30 定了两次口径，最终是：**折叠只藏「文字解释」**（说明段 + 备注段），
 * 其余（协议 id / 内置还是沙箱 / 能力标签 / 平台列表）折叠时也一直显示 ——
 * 原话「折叠的时候显示的信息太少了，只需要隐藏文字解释就好了的」。
 */
const expandedProtocols = ref([])
function toggleProtocol(id) {
  expandedProtocols.value = expandedProtocols.value.includes(id)
    ? expandedProtocols.value.filter(x => x !== id)
    : [...expandedProtocols.value, id]
}

/** 能力代号 → 中文标签（后端返回的是稳定代号，展示文案在这里收口） */
const CAPABILITY_LABELS = {
  search: '搜索',
  charts: '榜单',
  playlist: '歌单',
  lyric: '歌词',
  music_url: '取直链',
}
function capabilityLabel(c) {
  return CAPABILITY_LABELS[c] || c
}

/**
 * 服务端洛雪宿主状态（GET /api/lx/host）：off / starting / ready / failed / stopped。
 *
 * 2026-10-30（用户）：这一块要**能开关**（「没看到……开启宿主」），不能只做展示 ——
 * 所以开关走 POST /api/lx/host，当场起停子进程，不用重启应用。
 * 状态字段来自后端 /api/lx/host 的 data（state / enabled / base / error / scripts…），
 * 兼容旧后端（没有这个接口）：降级只读 GET /api/download/backend/status 的 lx_host。
 */
const lxHost = ref('')          // 只保留状态码，给 lxHostReady / lxHostLabel 用
const lxHostDetail = ref('')    // 就绪/失败时的补充说明（base / error）
const lxHostDir = ref('')       // 脚本目录（失败时给用户看「去哪里找」）
const lxHostOn = ref(false)     // 当前配置里是否开启（=开关当前态）
const lxHostSwitching = ref(false)
/** 落雪宿主卡的展开状态（与协议卡同语义：折叠只藏两段文字解释） */
const lxHostExpanded = ref(false)
/** 已导入脚本数（取 /api/protocols 里 lx 协议的 source_count，与旧 LX 卡同口径） */
const lxHostScriptCount = computed(() => {
  const lx = (protocols.value || []).find(p => p && p.id === 'lx')
  return lx && typeof lx.source_count === 'number' ? lx.source_count : 0
})

const lxHostReady = computed(() => lxHost.value === 'ready')
const lxHostFailed = computed(() => lxHost.value === 'failed')
const lxHostLabel = computed(() => ({
  off: '未开启', starting: '启动中', ready: '已就绪', failed: '启动失败', stopped: '已停止',
})[lxHost.value] || '未知')
const lxHostCardSub = computed(() => {
  if (lxHost.value === 'ready') return '服务端已启动，平台直链取不到时会走它兜底'
  if (lxHost.value === 'failed') return '启动失败，看下面的原因'
  return '平台直链取不到音源时用它再兜一层（可选）'
})

async function loadLxHost() {
  try {
    const res = await LxHostAPI.get()
    const st = res?.data || res || {}
    if (st.available === false) {
      // 旧后端没这个接口：退回只读 /api/download/backend/status 的 lx_host，
      // 状态码能看，但没有开关（lxHostOn 保持 false，按钮会引导用户去更新后端）。
      await loadLxHostFallback()
      return
    }
    lxHost.value = String(st.state || '')
    const enabled = st.enabled ?? st.running
    lxHostOn.value = typeof enabled === 'boolean'
      ? enabled
      : ['ready', 'starting', 'failed'].includes(lxHost.value)
    lxHostDir.value = st.dir || ''
    lxHostDetail.value = st.state === 'ready'
      ? (st.base ? `已就绪：${st.base}` : '')
      : (st.error ? `启动失败：${st.error}` : '')
  } catch (e) {
    await loadLxHostFallback(e)
  }
}

async function loadLxHostFallback(err) {
  try {
    const res = await BackendDownloadAPI.status()
    const st = res?.data || res || {}
    const code = String(st.lx_host ?? st.lxHost ?? '')
    lxHost.value = code === 'off' ? 'off' : (code || '')
    // 旧后端没给 enabled，按状态猜：ready/starting/failed 都说明配置开着
    lxHostOn.value = ['ready', 'starting', 'failed'].includes(code)
  } catch (e2) {
    console.warn('[lxhost] status failed:', err || e2)
  }
}

/**
 * 开关宿主。**成功后立刻重读状态** —— 起停是异步的（Apply 是同步调用，
 * 但进程起来是另一回事），先按后端回的 data 填，再拉一次拿最新。
 */
async function toggleLxHost() {
  if (lxHostSwitching.value) return
  lxHostSwitching.value = true
  try {
    const res = await LxHostAPI.set({ enabled: !lxHostOn.value })
    if (res?.code !== 200) {
      // 后端没接线（旧后端）：说清楚只能改配置后重启，不要假装成功
      pageError.value = res?.message || '开关失败：当前后端不支持运行时开关服务端洛雪宿主'
    }
  } catch (e) {
    pageError.value = `开关失败：${describeError(e)}`
  } finally {
    lxHostSwitching.value = false
    await loadLxHost()
  }
}

async function loadProtocols() {
  try {
    const res = await ProtocolAPI.list()
    if (res?.code === 200) {
      protocols.value = res.data?.protocols || []
      protocolSummary.value = res.data?.summary || ''
    }
  } catch (e) {
    // 协议总览是辅助信息，拉取失败不影响音源管理主流程
    console.warn('[protocols] load failed:', e)
  }
}

// 每秒滴答一次，驱动熔断倒计时刷新
const nowTs = ref(Date.now())
let tickTimer = null


/** 该音源在运行时已注册的平台（未加载则返回空） */
function getPlatforms(id) {
  try {
    return lxRuntime.getPlatforms(id)
  } catch (_) {
    return []
  }
}

/** 汇总单个音源的健康视图（依赖 nowTs 以驱动倒计时刷新） */
function healthOf(id) {
  void nowTs.value
  const available = sourceHealth.isAvailable(id)
  const rec = sourceHealth.get(id)
  let badgeClass = 'bg-[var(--ys-surface-sunken)] text-gray-500'
  let dotClass = 'bg-[var(--ys-line-control)]'
  if (!available) {
    badgeClass = 'bg-rose-50 text-rose-600'
    dotClass = 'bg-rose-400'
  } else {
    const st = sourceHealth.statusOf(id)
    if (st === 'healthy') {
      // 写死绿/红（用户 2026-10-30：测试条不跟全局主题色）—— emerald 会随主题变
      badgeClass = 'bg-[#22c55e]/10 text-[#22c55e]'
      dotClass = 'bg-[#22c55e]'
    } else if (st === 'warning') {
      badgeClass = 'bg-amber-50 text-amber-600'
      dotClass = 'bg-amber-400'
    }
  }
  return {
    available,
    label: sourceHealth.statusLabel(id),
    badgeClass,
    dotClass,
    lastError: rec?.lastError || '',
  }
}

/**
 * 已测到的延迟数字（没有则空串）。
 * 测速按钮靠它决定显示什么：空 → 显示测速图标；有值 → 直接显示数字（用户要求）。
 */
function measuredLatency(id) {
  const v = latencies.value[id]
  if (v === '异常') return '异常'
  if (v) return v
  const rec = sourceHealth.get(id)
  if (rec?.lastLatencyMs > 0) return `${Math.round(rec.lastLatencyMs)}ms`
  // 再回落到**持久化的测速记录**：刷新页面后 `latencies` 是空的，
  // 但记录点还在 —— 不回落到它就会出现「点是红的、按钮却还是灰色图标」的不一致。
  const hist = probeHistory.value[id]
  const last = hist && hist[hist.length - 1]
  if (last) return last.ok ? `${last.ms}ms` : '异常'
  return ''
}

async function loadSources() {
  try {
    const res = await SourcesAPI.list()
    if (res.code === 200) {
      sources.value = res.data.sources || []
      // 启用池：新字段优先；老后端只给单值 active_id 时降级成单元素池
      const pool = Array.isArray(res.data.active_source_ids) && res.data.active_source_ids.length
        ? res.data.active_source_ids
        : (res.data.active_id ? [res.data.active_id] : [])
      activeSourceIds.value = pool
      emitPool()
      // 池里的源都要把脚本载进运行时（取链要按池顺序挑）
      for (const id of pool) await loadScriptIntoRuntime(id)
    }
  } catch (err) { console.error('Failed to load sources:', err) }
}

async function loadScriptIntoRuntime(sourceId) {
  try {
    const meta = sources.value.find(s => s.id === sourceId)
    if (!meta) return
    const res = await SourcesAPI.getScript(sourceId)
    if (res.code === 200) { await lxRuntime.loadScript(meta, res.data.script); emit('source-changed', meta) }
  } catch (e) { console.warn('Failed to load script:', e) }
}

/**
 * 点卡片 = 切换该音源的启用状态（多选）。
 * 不再有独立的「启用」按钮 —— 用户 2026-09-30 明确要求。
 */
async function toggleSource(id) {
  const turningOn = !isActive(id)
  pageError.value = ''
  try {
    const res = await SourcesAPI.setActive(id, turningOn)
    const bad = apiError(res, turningOn ? '启用失败' : '停用失败')
    if (bad) {
      pageError.value = bad
      logError('切换音源', bad, `code=${res?.code} message=${res?.message}`)
      return
    }
    // 以服务端返回的池为准（顺序就是优先级），别在本地自己拼
    const pool = Array.isArray(res.data?.active_source_ids) ? res.data.active_source_ids : null
    if (pool) activeSourceIds.value = pool
    else if (turningOn) activeSourceIds.value = [...activeSourceIds.value, id]
    else activeSourceIds.value = activeSourceIds.value.filter(x => x !== id)
    if (turningOn) await loadScriptIntoRuntime(id)
    emitPool()
    logInfo('切换音源', `${sourceName(id)} ${turningOn ? '已启用' : '已停用'}`, `pool=${activeSourceIds.value.join(',')}`)
  } catch (e) {
    pageError.value = fail('切换音源', e)
  }
}

/** 音源显示名：找不到就退回 id，别在提示里显示空白 */
function sourceName(id) {
  return sources.value.find(s => s.id === id)?.name || id
}

/**
 * 把音源加进启用池（导入后自动启用用）。
 * 与 toggleSource 的差别：不做 isActive 判断、不往 pageError 里写 ——
 * 自动流程一次可能启用好几个，失败只进日志，不该用红条打断用户。
 * 返回是否真的启用了。
 */
async function enableSource(id) {
  if (isActive(id)) return true
  try {
    const res = await SourcesAPI.setActive(id, true)
    const bad = apiError(res, '启用失败')
    if (bad) {
      logWarn('自动启用音源', `${sourceName(id)} 启用失败`, bad)
      return false
    }
    // 以服务端返回的池为准（顺序就是优先级），别在本地自己拼
    const pool = Array.isArray(res.data?.active_source_ids) ? res.data.active_source_ids : null
    activeSourceIds.value = pool || [...activeSourceIds.value, id]
    await loadScriptIntoRuntime(id)
    emitPool()
    return true
  } catch (e) {
    logWarn('自动启用音源', `${sourceName(id)} 启用异常`, describeError(e))
    return false
  }
}

/** 「还没准备好」这类失败最多试几次（含首次） */
const PROBE_NOT_READY_RETRIES = 3
const PROBE_NOT_READY_BACKOFF_MS = 700
/** 探测回了「还没好」之后，最多等脚本 init 完多久（等到了就不必再睡满退避） */
const PROBE_INIT_WAIT_MS = 5000

/** 最近一次探测的**原始报错**（按音源 id）。卡片上只显示「异常」两个字，原因得留给导入报告用 */
const probeErrors = new Map()

/**
 * 真实探针：实际发起一次取链，并把结果计入熔断/健康度。
 * 返回 true=可用、false=确定失败、null=没探（已在探 / 后台轻量模式撞上初始化窗口）。
 *
 * opts.light：后台巡检用。区别只有三点，都是为了「别让后台把主线程占满」：
 *   · 只试 1 次，不重试（重试是给「用户正等着结果」的导入流程用的）
 *   · 不等脚本 init（那个 waitInited 一次最多 5s，是 29 源压测里卡死 30 秒的元凶）
 *   · 撞上「还没准备好」**不记失败**，否则正常音源会被误判成红点，进而被「清理失效音源」连坐
 */
async function probeOne(id, opts = {}) {
  if (probingIds.value.includes(id)) return null
  const light = !!opts.light
  const meta = sources.value.find(s => s.id === id)
  if (meta && !lxRuntime.hasHandler(id)) {
    await loadScriptIntoRuntime(id)
  }
  probingIds.value = [...probingIds.value, id]
  try {
    // 冷加载的音源是**两段式**的：脚本先异步拉远程配置，这期间它照常注册 handler，
    // 但取链时回一句自己的「服务初始化中，请稍后」。
    // 导入后立刻自动测试正好撞进这个窗口 —— 实测 2026-09-30：一个完全正常的音源
    // 副本被判成「不可用」（日志：星海音乐源 取链失败 | 服务初始化中，请稍后）。
    // 所以对「还没准备好」这一类：先等脚本自己 init 完，再退避重试，而不是直接记失败。
    let res = null
    let lastErr = null
    let probedPlatform = ''
    const attempts = light ? 1 : PROBE_NOT_READY_RETRIES
    for (let attempt = 0; attempt < attempts; attempt++) {
      const platforms = getPlatforms(id)
      const platform = chooseProbePlatform(platforms, officialPlatform.value)
      probedPlatform = platform
      res = await lxRuntime.probeSource(id, platform)
      if (res.ok || !isNotReadyError(res.error)) break
      lastErr = res.error
      // 平台列表为空 = 脚本还没 send('inited')，此时盲选 'kw' 本身就不可靠
      // 后台轻量模式不等 —— 这一等就是压测里「检测中 0/29 卡 30 秒」的来源
      if (!light && !platforms.length) await lxRuntime.waitInited(id, PROBE_INIT_WAIT_MS)
      if (light) break
      await new Promise(r => setTimeout(r, PROBE_NOT_READY_BACKOFF_MS))
    }
    if (light && !res.ok && isNotReadyError(res.error)) {
      // 还没准备好 ≠ 坏了：后台这次当作没探过，下一轮巡检再说
      logInfo('音源探测', `${meta?.name || id} 后台巡检跳过（${lastErr}）`)
      return null
    }
    latencies.value = { ...latencies.value, [id]: res.ok ? `${res.latencyMs}ms` : '异常' }
    recordProbe(id, res.ok, res.latencyMs, probedPlatform)
    // 卡片上只显示「异常」两个字，具体原因（脚本原始报错）进日志 + 留给导入报告展示
    if (res.ok) probeErrors.delete(id)
    else {
      // probeSource 返回的 error 已经是 explain 过的（见 lx-runtime.js），
      // 这里必须拿 rawError 再翻译一次，否则套娃
      probeErrors.set(id, explainSourceError(res.rawError || res.error))
      logWarn('音源探测', `${meta?.name || id} 取链失败`, res.error)
    }
    return !!res.ok
  } catch (e) {
    latencies.value = { ...latencies.value, [id]: '异常' }
    recordProbe(id, false, 0, probedPlatform)
    probeErrors.set(id, explainSourceError(e))
    logError('音源探测', `${meta?.name || id} 探测异常`, describeError(e))
    return false
  } finally {
    probingIds.value = probingIds.value.filter(x => x !== id)
  }
}

/**
 * 一键清理失效音源。
 *
 * 与后端 /api/sources/cleanup 的区别（别搞混）：
 *   · cleanup 清的是**内容重复**的音源（按脚本哈希去重）
 *   · 这里清的是**取不到链**的音源（真实探针判定）
 * 两者解决的问题不同，所以都保留。
 *
 * 探测是串行的：同时打多个音源既容易被风控，也让结果难判断。
 */
/**
 * 判据本身（`DEAD_STREAK` + `isDeadByHistory`）搬去了 `services/probePlan.js`：
 * 后台巡检要「跳过已熔断的源」、这个按钮要「清掉已熔断的源」，两处必须同一个口径，
 * 否则会出现「巡检还在敲它、但按钮说它已经死了」这种自相矛盾。
 * 那边的判据是纯函数，有单测兜着（`probePlan.test.mjs`）。
 */
async function cleanupDeadSources() {
  if (cleaning.value || !sources.value.length) return
  cleanupMsg.value = ''

  const streak = deadStreak.value
  const dead = sources.value.filter(s => isDeadByHistoryOf(probeHistory.value, s.id, streak))
  if (!dead.length) {
    cleanupMsg.value = `没有连续失败 ${streak} 次的音源（判据来自下方的测速记录点）`
    return
  }

  if (!deadCleanupArmed.value || deadCleanupCount.value !== dead.length) {
    deadCleanupCount.value = dead.length
    deadCleanupArmed.value = true
    clearTimeout(deadCleanupTimer)
    deadCleanupTimer = setTimeout(resetDeadCleanupArm, 5000)
    return
  }
  resetDeadCleanupArm()

  cleaning.value = true
  try {
    const res = await SourcesAPI.batchDelete(dead.map(d => d.id))
    if (res?.code === 200) {
      cleanupMsg.value = `已移除 ${dead.length} 个失效音源`
      await loadSources()
      emit('source-changed')
    } else {
      cleanupMsg.value = '移除失败：' + apiError(res, '未知原因')
    }
  } catch (e) {
    cleanupMsg.value = '清理出错：' + fail('清理失效音源', e)
  } finally {
    cleaning.value = false
  }
}

/** 全部检测：并发上限 2，逐个真实取链 */
async function probeAllSources() {
  isPinging.value = true
  probeDone.value = 0
  const queue = [...sources.value]
  const workers = Array.from({ length: Math.min(2, queue.length) }, async () => {
    while (queue.length) {
      const s = queue.shift()
      await probeOne(s.id)
      probeDone.value++
    }
  })
  await Promise.all(workers)
  isPinging.value = false
}

async function testActiveResolution() {
  if (!activeSourceId.value) {
    testOk.value = false
    testMsg.value = '请先选择并启用一个音源'
    return
  }
  isTesting.value = true
  testMsg.value = ''
  const meta = sources.value.find(s => s.id === activeSourceId.value)
  const name = meta?.name || '当前音源'
  try {
    const platforms = getPlatforms(activeSourceId.value)
    const platform = chooseProbePlatform(platforms, officialPlatform.value)
    const res = await lxRuntime.probeSource(activeSourceId.value, platform)
    latencies.value = { ...latencies.value, [activeSourceId.value]: res.ok ? `${res.latencyMs}ms` : '异常' }
    if (res.ok) {
      testOk.value = true
      testMsg.value = `解析正常（${platform.toUpperCase()} · ${res.latencyMs}ms）—— 这个音源可以正常播放。`
      logInfo('音源解析测试', `${name} 正常`, `${platform} ${res.latencyMs}ms`)
    } else {
      // 失败原因（脚本原始报错）只进日志；界面上给结论 + 该怎么做
      testOk.value = false
      testMsg.value = '解析失败，这个音源当前取不到直链。换一个音源试试，或到「日志」看具体原因。'
      logError('音源解析测试', `${name} 取不到直链`, res.error)
    }
  } catch (e) {
    testOk.value = false
    testMsg.value = fail('音源解析测试', e)
  } finally {
    isTesting.value = false
  }
}

function resetHealth(id) {
  sourceHealth.reset(id)
  const next = { ...latencies.value }
  delete next[id]
  latencies.value = next
}

function resetAllHealth() {
  sourceHealth.resetAll()
  latencies.value = {}
}

/** 读一个 File 成文本（读失败给空串，别让一个坏文件炸掉整批） */
function readTextFile(f) {
  return new Promise((resolve) => {
    const reader = new FileReader()
    reader.onload = (ev) => resolve({ filename: f.name, content: String(ev.target.result || '') })
    reader.onerror = () => resolve({ filename: f.name, content: '' })
    reader.readAsText(f)
  })
}

/**
 * 一批 File → 并入待导入列表（**点选和拖拽共用这一条**）。
 *
 * 被拒的文件（.txt/图片/拖进来的文件夹）不静默吞掉：`dropNotice` 里说清楚忽略了几个、叫什么。
 * 拖拽最容易出的问题就是「什么也没发生，用户以为成功了」。
 */
async function addPickedFiles(files = []) {
  const list = Array.from(files || [])
  if (!list.length) return
  const byName = new Map()
  for (const f of list) if (!byName.has(f.name)) byName.set(f.name, f)
  const { scripts, rejected } = splitScriptNames(list.map(f => f.name))
  const items = await Promise.all(scripts.map(name => readTextFile(byName.get(name))))
  pickedFiles.value = mergePicked(pickedFiles.value, items)

  const parts = []
  if (rejected.length) parts.push(rejectedText(rejected))
  const over = overflowText(pendingTotal.value)
  if (over) parts.push(over)
  dropNotice.value = parts.join(' · ')
}

/** 多选本地 .js，读成文本暂存（真正的提交在 submitBatchImport） */
function handleFilesPick(e) {
  const files = Array.from(e.target.files || [])
  e.target.value = '' // 允许重复选同一文件（File 对象已经拿到手了）
  addPickedFiles(files)
}

// ── 拖拽导入 ──
// 整块虚线区域都能接：用户会往空白处扔文件，只让 file input 自己可拖是拦不住的。
//
// 高亮**不靠 dragenter/dragleave 配对**（那套一定会闪）：
// 鼠标划过子元素时 dragleave 会冒泡出来，而 enter/leave 的到达顺序与次数各浏览器不一致，
// 计数法要么闪一下、要么漏掉一次 leave 就永久亮着。改成心跳：
// `dragover` 在指针停留期间会持续触发（约每 50ms 一次，子元素上也会冒泡上来），
// 只要它停了就说明指针走了 —— 150ms 无 dragover 自动熄灭，任何漏事件都不会卡住。
function onDragEnter() {
  isDragging.value = true
}

/** dragover 必须 preventDefault，否则浏览器不认这是个合法落点（模板里已经 .prevent） */
function onDragOver() {
  isDragging.value = true
  if (dragHeartbeat) clearTimeout(dragHeartbeat)
  dragHeartbeat = setTimeout(() => {
    dragHeartbeat = 0
    isDragging.value = false
  }, 150)
}

function stopDragHighlight() {
  if (dragHeartbeat) { clearTimeout(dragHeartbeat); dragHeartbeat = 0 }
  isDragging.value = false
}

/**
 * 落点：优先当文件收；一个文件都没有时，看是不是拖进来的一段文本
 * （从浏览器标签页拖一条脚本直链过来是最自然的动作），能捞出链接就填进 URL 框。
 */
async function onDrop(e) {
  stopDragHighlight()
  const dt = e.dataTransfer
  const files = Array.from(dt?.files || [])
  if (files.length) {
    await addPickedFiles(files)
    return
  }
  const text = dt?.getData?.('text/uri-list') || dt?.getData?.('text/plain') || ''
  const urls = urlsFromText(text)
  if (urls.length) {
    importUrls.value = [importUrls.value.trim(), ...urls].filter(Boolean).join('\n')
    dropNotice.value = `已从拖拽内容里识别 ${urls.length} 条链接`
    return
  }
  dropNotice.value = `没识别到脚本 —— 拖 .js / .mjs / .cjs 文件，或一条脚本直链（一次最多 ${MAX_IMPORT_ITEMS} 条）`
}

/**
 * 批量导入：URL + 本地脚本一次提交。
 *
 * 导入完成后（可选）逐个真实取链测试 —— 这正是用户要的「导入后自动测试」，
 * 省得导完还要一个个点「测试」。
 */
async function submitBatchImport() {
  if (!hasPendingImport.value || isImporting.value) return

  const urls = importUrls.value
    .split('\n')
    .map(s => s.trim())
    .filter(s => s && !s.startsWith('#'))

  isImporting.value = true
  importReport.value = null
  importError.value = ''
  try {
    const res = await SourcesAPI.importBatch(urls, pickedFiles.value)
    const bad = apiError(res, '导入失败')
    if (bad) {
      importError.value = bad
      logError('导入音源', bad, `code=${res?.code} message=${res?.message}`)
      return
    }
    const data = res.data || {}
    const items = data.results || []
    importReport.value = {
      imported: data.imported || 0,
      // 后端已给出统计，优先用它；缺失时再按状态兜底
      skipped: data.skipped ?? items.filter(r => r.status === 'skipped').length,
      failed: data.failed ?? items.filter(r => r.status === 'failed').length,
      items,
    }
    const rep = importReport.value
    logInfo(
      '导入音源',
      `导入完成：成功 ${rep.imported}，跳过 ${rep.skipped}，失败 ${rep.failed}`,
      `urls=${urls.length} files=${(pickedFiles.value || []).length}`,
    )
    // 逐条失败原因太长，界面只留前 8 条摘要，完整明细进日志
    const badItems = items.filter(r => r.status === 'failed')
    if (badItems.length) {
      logError(
        '导入音源',
        `${badItems.length} 个音源导入失败`,
        badItems.map(r => `${r.name || r.source || '?'}: ${r.reason || '未知原因'}`).slice(0, 20).join('；'),
      )
    }

    // 清空输入，但保留弹窗让用户看到结果
    importUrls.value = ''
    pickedFiles.value = []
    await loadSources()
    emit('source-changed')

    if (autoTestAfterImport.value && importReport.value.imported > 0) {
      const ids = items.filter(r => r.status === 'imported' && r.id).map(r => r.id)
      await probeMany(ids)
    } else {
      // 没开自动测试（或一个都没导进来）也要给结论 —— 否则关掉弹窗就什么都不知道了
      const r = importReport.value
      importNotice.value = `导入完成：成功 ${r.imported} 个`
        + (r.skipped ? ` · 跳过 ${r.skipped} 个（已存在）` : '')
        + (r.failed ? ` · 失败 ${r.failed} 个` : '')
    }
  } catch (err) {
    importError.value = fail('导入音源', err)
  } finally {
    isImporting.value = false
  }
}

/**
 * 逐个测试（串行，避免同时打多个音源），**收集结果并按导入顺序自动启用测通的**。
 * 用户 2026-09-30：导入后测试 → 自动选择成功的音源 → 失败的可以点击再测试。
 * 旧实现只 `await probeOne(id)` 数了个进度，既不收集也不启用，跑完连个结论都没有。
 */
async function probeMany(ids) {
  importProbeDone.value = 0
  importTest.value = { total: ids.length, ok: [], fail: [], enabledCount: 0, running: true }
  for (const id of ids) {
    const passed = await probeOne(id)
    // probeOne 在「已在探测中」时返回 null，那种情况既不算成功也不算失败
    if (passed !== null) {
      ;(passed ? importTest.value.ok : importTest.value.fail)
        .push({ id, name: sourceName(id), reason: probeErrors.get(id) || '' })
    }
    importProbeDone.value++
  }
  importTest.value.running = false
  await enableProbedSources()
  await nextTick()
  // 结果块在弹窗里可能被滚出视野 —— 主动带用户看一眼（这就是「没有提醒」的另一半原因）
  document.getElementById('import-report')?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
}

/** 把刚测通的音源按导入顺序追加到启用池，然后写终态结论 */
async function enableProbedSources() {
  const t = importTest.value
  if (!t) return
  let enabled = 0
  for (const it of t.ok) {
    if (await enableSource(it.id)) enabled++
  }
  t.enabledCount = enabled
  finishImportNotice()
}

/** 终态结论条：弹窗里一份，页面正文顶部一份（关掉弹窗也看得到） */
function finishImportNotice() {
  const t = importTest.value
  if (!t) return
  const parts = [`${t.ok.length} 个可用`]
  if (t.enabledCount) parts.push(`已自动启用 ${t.enabledCount} 个`)
  if (t.fail.length) parts.push(`${t.fail.length} 个不可用（可点「再测试」）`)
  importNotice.value = `测试完成：${parts.join(' · ')}`
}

/** 失败项「再测试」：测通了就挪到可用列表并自动启用，仍失败就刷新原因 */
async function retestImportItem(it) {
  const passed = await probeOne(it.id)
  const t = importTest.value
  if (!t) return
  if (!passed) {
    // 原因会变（上一次「初始化中」这次可能变成 502）—— 不刷新就是骗人
    const fresh = t.fail.find(x => x.id === it.id)
    if (fresh) fresh.reason = probeErrors.get(it.id) || fresh.reason
    return
  }
  t.fail = t.fail.filter(x => x.id !== it.id)
  t.ok.push({ id: it.id, name: it.name })
  if (await enableSource(it.id)) t.enabledCount++
  finishImportNotice()
}

/** 打开导入弹窗（清掉上一轮的结果与输入） */
function openImportModal() {
  importUrls.value = ''
  pickedFiles.value = []
  importReport.value = null
  importProbeDone.value = 0
  importTest.value = null
  importNotice.value = ''
  importError.value = ''
  dropNotice.value = ''
  stopDragHighlight()
  apiMsg.value = ''
  apiOk.value = false
  showImportModal.value = true
}

/**
 * 按服务地址接入：后端会自动探测协议（私有 REST / 标准 LX Server / 自建中转 API），
 * 所以这里不需要用户选协议 —— 只填地址（和可选令牌）就行。
 */
async function submitApiSource() {
  const base = apiBaseUrl.value.trim()
  if (!base || isImporting.value) return

  isImporting.value = true
  apiMsg.value = ''
  apiOk.value = false
  try {
    const res = await SourcesAPI.apiSave({
      base_url: base,
      token: apiToken.value.trim(),
      name: apiName.value.trim(),
    })
    if (res.code !== 200) {
      apiOk.value = false
      apiMsg.value = apiError(res, '接入失败')
      logError('接入服务型音源', apiMsg.value, `code=${res?.code} message=${res?.message} base_url=${base}`)
      return
    }
    const d = res.data || {}
    apiOk.value = true
    apiMsg.value = [
      `服务地址：${d.base_url}`,
      `识别协议：${d.label || d.protocol}`,
      d.note ? `探测说明：${d.note}` : '',
      d.has_token ? '已保存令牌' : '未使用令牌',
    ].filter(Boolean).join('\n')

    apiBaseUrl.value = ''
    apiToken.value = ''
    apiName.value = ''
    await loadApiSources()
    emit('source-changed')
  } catch (e) {
    apiOk.value = false
    apiMsg.value = fail('接入服务型音源', e)
  } finally {
    isImporting.value = false
  }
}

/** 拉取已接入的 API 音源列表，并同步登记到运行时（否则它们不参与取链轮询） */
async function loadApiSources() {
  try {
    const res = await SourcesAPI.apiList()
    if (res?.code === 200) {
      apiSources.value = res.data?.sources || []
      lxRuntime.setApiSources(apiSources.value)
    }
  } catch (_) {
    // 列表拉不到不影响主流程
  }
}

/** 删除一个 API 音源 */
async function removeApiSource(item) {
  pageError.value = ''
  try {
    await SourcesAPI.apiDelete(item.id)
    await loadApiSources()
    emit('source-changed')
    logInfo('移除服务型音源', `已移除「${item.name || item.id}」`)
  } catch (e) {
    pageError.value = fail('移除服务型音源', e)
  }
}

async function deleteSource(id) {
  const delName = sourceName(id)
  pageError.value = ''
  try {
    const res = await SourcesAPI.delete(id)
    const bad = apiError(res, '删除失败')
    if (bad) {
      pageError.value = bad
      logError('删除音源', bad, `code=${res?.code} message=${res?.message} id=${id}`)
      return
    }
    sourceHealth.reset(id)
    await loadSources()
    logInfo('删除音源', `已删除「${delName}」`)
  } catch (err) {
    pageError.value = fail('删除音源', err)
  }
}

// ── 定时巡检：每 5 分钟探一轮，但**只探有用的、且每轮有预算**（用户 2026-09-30 要求） ──
// 旧实现是「把全部音源串行重探一遍」（含未启用、含已失效），音源一多后台就近似「永远在探」：
// 29 源压测一轮 60~90s、主线程阻塞 1.8s、前 30 秒卡在「检测中 0/29」。
// 现在选源交给 services/probePlan.js（纯函数，有单测），探测走 probeOne(id, { light: true })，
// 单轮工作量恒定，跟音源总数无关。
// 巡检间隔的唯一出处在 services/probePlan.js（PROBE_SWEEP_INTERVAL_MS = 1 小时）。
//
// 为什么从 5 分钟拉长到 1 小时（2026-12-02 用户要求）：一次巡检 = 一次**真实取链**
// （probeSource 会真跑脚本的 musicUrl + 拉一段 Range 校验），而不少音源的脚本背后
// 是「每日 N 次」计费的接口 —— 5 分钟一轮、每轮 6 个源，一天就是 1700 多次调用。
// 巡检的意义只是「标出坏源」，不需要那么勤；用户想立刻知道某个源通不通，
// 页面上本来就有单源「测速」和「全部检测」。
const PROBE_INTERVAL_MS = PROBE_SWEEP_INTERVAL_MS
let autoProbeTimer = 0
let autoProbeBusy = false
/** 上一轮巡检停下的位置：下一轮从这儿接着走（环形轮转，保证每个候选迟早被探到） */
let sweepCursor = 0

async function autoProbeSweep() {
  if (!probeSweepEnabled.value) return
  // 不看 visibilityState：巡检是常驻的，页面切到后台（用户去干别的）也该继续攒成绩，
  // 否则「只在开着音源页时才有样本」—— 那正是以前成绩单空着的另一半原因。
  if (autoProbeBusy || !sources.value.length) return
  autoProbeBusy = true
  try {
    const plan = sweepPlan({
      sources: sources.value,
      activeIds: activeSourceIds.value,
      history: probeHistory.value,
      cursor: sweepCursor,
      budget: SWEEP_BUDGET,
    })
    sweepCursor = plan.nextCursor
    let okCount = 0
    let failCount = 0
    const failedNames = []
    for (const id of plan.ids) {
      const ok = await probeOne(id, { light: true })
      if (ok === true) okCount++
      else if (ok === false) {
        failCount++
        failedNames.push(sources.value.find(s => s.id === id)?.name || id)
      }
      await new Promise(r => setTimeout(r, 400))
    }
    // 每轮留一行账：不然用户只能靠「成绩单里有没有样本」猜巡检到底跑没跑
    //（2026-12-03 用户就是因此以为「从来没巡过」）。
    if (okCount || failCount) {
      const tail = failedNames.length ? `，失败：${failedNames.join('、')}` : ''
      logInfo('音源巡检', `本轮探了 ${okCount + failCount} 个（成功 ${okCount}，失败 ${failCount}）${tail}`)
    }
  } finally {
    autoProbeBusy = false
  }
}

function startAutoProbe() {
  stopAutoProbe()
  // 开关关着就别再挂定时器 —— 挂着也没用（autoProbeSweep 第一行就返回），
  // 但留着会让人以为还在巡检。
  if (!probeSweepEnabled.value) return
  autoProbeTimer = setInterval(autoProbeSweep, PROBE_INTERVAL_MS)
}

/** 开关一按立刻生效：开 → 立刻挂上定时器；关 → 立刻拆掉，不等下一轮。 */
function toggleProbeSweep() {
  probeSweepEnabled.value = !probeSweepEnabled.value
  savePref(PROBE_SWEEP_KEY, probeSweepEnabled.value ? '1' : '0')
  if (probeSweepEnabled.value) {
    startAutoProbe()
  } else {
    stopAutoProbe()
  }
  logInfo('音源巡检', probeSweepEnabled.value
    ? '已开启后台巡检：每小时一轮，每轮最多 6 个源'
    : '已暂停后台巡检：页面不再自动发起取链（手动「测速」「全部检测」仍然可用）')
}

function stopAutoProbe() {
  if (autoProbeTimer) { clearInterval(autoProbeTimer); autoProbeTimer = 0 }
}

/** 1 秒心跳：只用来刷卡片上「多久前失败」的相对时间。 */
function startTick() {
  stopTick()
  tickTimer = setInterval(() => { nowTs.value = Date.now() }, 1000)
}

function stopTick() {
  if (tickTimer) { clearInterval(tickTimer); tickTimer = 0 }
}

// ── 外挂音源（musicdl sidecar，v2.1.83）────────────────────────────────
//
// 三个平台短码与 sidecar 的 `core.SOURCES` 一一对应；`kg` / `kw` 的提示里写明
// 「打开后搜索与解析都改走 musicdl」—— 因为一个平台只能有一个 id 空间，
// 一半原生一半外挂就是「搜得到、点开放不出」。
// ⚠️ `tip` 里的实测结论来自 v2.1.87 真机（同一关键词、单源）：
// 咪咕 2.1 秒出 5 条；千千与 B站 **超过 12 秒且一条都没出过**（连续多次都是 0）。
// 所以后两个默认不开 —— 开着只会让每次搜索为它们空等。
const MUSICDL_PLATFORMS = [
  { id: 'mg', name: '咪咕', tip: '曲率原生没有 —— 纯增量（实测可用）' },
  { id: 'bq', name: '千千', tip: '实测超过 12 秒且一条都没搜出来 —— 默认关，想试可以开' },
  { id: 'bi', name: 'B站', tip: '实测超过 12 秒且一条都没搜出来 —— 默认关，想试可以开' },
  { id: 'kg', name: '酷狗', tip: '原生搜得到、拿不到直链；打开后搜索与解析都改走 musicdl' },
  { id: 'kw', name: '酷我', tip: '原生搜得到、拿不到直链；打开后搜索与解析都改走 musicdl' },
]

const musicdlPageOpen = ref(false)
const musicdlEnabled = ref(false)
const musicdlSources = ref([])
/** /api/musicdl/status 的结果（sidecar 现况）。null = 还没查到 */
const musicdlStatus = ref(null)
const musicdlBusy = ref(false)
const musicdlErr = ref('')

/** sidecar 的 state → 徽章。off/preparing/starting/ready/failed/stopped */
const musicdlBadge = computed(() => {
  if (!musicdlEnabled.value) return { text: '已关闭', cls: 'border-[var(--ys-border)] text-gray-500' }
  const st = musicdlStatus.value?.sidecar?.state || ''
  if (st === 'ready') return { text: '运行中', cls: 'border-emerald-200 bg-emerald-50 text-emerald-600' }
  if (st === 'preparing') return { text: '准备中', cls: 'border-amber-200 bg-amber-50 text-amber-600' }
  if (st === 'starting') return { text: '启动中', cls: 'border-amber-200 bg-amber-50 text-amber-600' }
  if (st === 'failed') return { text: '启动失败', cls: 'border-rose-200 bg-rose-50 text-rose-600' }
  if (st === 'stopped') return { text: '已停止', cls: 'border-[var(--ys-border)] text-gray-500' }
  return { text: '待启动', cls: 'border-[var(--ys-border)] text-gray-500' }
})

/**
 * 一行说明。**失败与准备都要说清**：
 * 「装依赖失败」和「平台被风控」在界面上长得一模一样，不说清就无从下手。
 */
const musicdlNote = computed(() => {
  if (musicdlErr.value) return musicdlErr.value
  const data = musicdlStatus.value
  if (!data) return ''
  if (data.available === false) return '这个构建里没有带 sidecar 源码（安装包不完整）。'
  const sc = data.sidecar || {}
  if (sc.state === 'failed') return `启动失败：${sc.error || '原因见日志'}`
  if (sc.state === 'preparing') return sc.note || '正在准备 Python 环境…'
  if (sc.state === 'starting') return sc.note || '正在启动外挂进程…'
  if (sc.state === 'ready') {
    const names = MUSICDL_PLATFORMS.filter((p) => (data.sources || []).includes(p.id)).map((p) => p.name)
    return `已就绪，当前启用：${names.join('、') || '（无）'}`
  }
  return ''
})

const musicdlNoteTone = computed(() => {
  const st = musicdlStatus.value?.sidecar?.state
  if (musicdlErr.value || st === 'failed') return 'text-rose-600'
  if (st === 'ready') return 'text-emerald-600'
  return 'text-gray-500'
})

async function loadMusicDL() {
  try {
    const cfg = await ConfigAPI.get()
    const c = cfg?.config || cfg?.data || cfg || {}
    musicdlEnabled.value = !!c.musicdl_enabled
    musicdlSources.value = Array.isArray(c.musicdl_sources) && c.musicdl_sources.length
      ? c.musicdl_sources
      : ['mg'] // 后端空名单 = 默认（只剩咪咕：千千/B站实测不可用）
    const st = await fetch(withBase('/api/musicdl/status'), { headers: { Accept: 'application/json' } })
    if (st.ok) musicdlStatus.value = (await st.json())?.data || null
  } catch (e) {
    musicdlErr.value = describeError(e)
  }
}

/** 局部 patch 保存：只提交动到的键，别的设置不受影响（与榜单开关同一套口径）。 */
async function saveMusicDL(patch) {
  musicdlBusy.value = true
  musicdlErr.value = ''
  try {
    await ConfigAPI.save(patch)
    // sidecar 是**异步**起的（建 venv + 装依赖要一两分钟）→ 保存完立刻拉一次状态，
    // 让界面马上显示「准备中」，之后用户切回来再看就是新的。
    await loadMusicDL()
  } catch (e) {
    musicdlErr.value = describeError(e)
    await loadMusicDL() // 回滚显示：以服务端为准
  } finally {
    musicdlBusy.value = false
  }
}

function toggleMusicDL() {
  const next = !musicdlEnabled.value
  musicdlEnabled.value = next
  saveMusicDL({ musicdl_enabled: next })
}

function toggleMusicDLPlatform(id) {
  const set = new Set(musicdlSources.value)
  if (set.has(id)) set.delete(id)
  else set.add(id)
  const next = MUSICDL_PLATFORMS.map((p) => p.id).filter((x) => set.has(x))
  musicdlSources.value = next
  // 空名单 = 回默认（后端语义），这里就按默认显示，避免「全不选」这种无意义状态
  saveMusicDL({ musicdl_sources: next })
}

onMounted(() => {
  loadMusicDL()
  loadSources()
  loadProtocols()
  loadLxHost()
  loadApiSources()
  startAutoProbe()
  loadDailyConfig().then(loadDailyStats)
  if (currentView.value === 'sources') startSourcePageRefresh()
  document.addEventListener('visibilitychange', refreshVisibleDailyStats)
  // 第一次进页面：还没有任何测速记录就先探一轮，不然要干等一小时才有记录点
  // （开关关着就别探 —— 用户明确说了不想自动消耗源的用量）。
  if (probeSweepEnabled.value && !Object.keys(probeHistory.value).length) {
    setTimeout(autoProbeSweep, 800)
  }
})

// ⚠️ 页面是**常驻**的（SwipePager 不卸载）：
//    心跳定时器在切走时停（每秒写响应式数据没理由留着）；
//    巡检定时器**不再随切走停**（2026-12-03 用户要求「后台常驻」）—— 以前切到
//    别的页面就 stopAutoProbe()，而用户不会一直停在音源页，于是半天也巡不了一轮，
//    成绩单永远是空的、排名推不动。现在只在组件卸载时停。
// 2026-10-17：原实现挂在 onActivated/onDeactivated 上 —— SwipePager 没有 KeepAlive，
// 那两个钩子从来不会触发（死代码）。改成 watch 导航总线的共享 currentView（本页 = sources）。
let dailyStatsTimer = 0

function refreshVisibleDailyStats() {
  if (currentView.value === 'sources' && !document.hidden) {
    nowTs.value = Date.now()
    loadDailyStats()
  }
}

function startSourcePageRefresh() {
  startTick()
  clearInterval(dailyStatsTimer)
  dailyStatsTimer = setInterval(refreshVisibleDailyStats, 60_000)
}

function stopSourcePageRefresh() {
  stopTick()
  clearInterval(dailyStatsTimer)
}

watch(currentView, (v) => {
  if (v === 'sources') {
    startSourcePageRefresh()
    refreshVisibleDailyStats()
    loadLxHost()
  } else {
    stopSourcePageRefresh()
  }
})

/**
 * 弹窗开着的时候，把**整页**的拖放默认行为都接管掉。
 *
 * 不接管的后果很具体：往弹窗之外（页面背景、或者拖歪了）松手，浏览器会直接
 * 打开那个 .js 文件 —— 页面跳走、输入全丢。落点统一走 onDrop，行为才一致。
 */
function guardPageDrop(e) { e.preventDefault() }
watch(showImportModal, (open) => {
  if (open) {
    document.addEventListener('dragover', guardPageDrop)
    document.addEventListener('drop', guardPageDrop)
  } else {
    document.removeEventListener('dragover', guardPageDrop)
    document.removeEventListener('drop', guardPageDrop)
    stopDragHighlight()
  }
})

onUnmounted(() => {
  stopSourcePageRefresh()
  document.removeEventListener('visibilitychange', refreshVisibleDailyStats)
  stopAutoProbe()
  clearTimeout(deadCleanupTimer)
  clearTimeout(sourceDeleteTimer)
  document.removeEventListener('dragover', guardPageDrop)
  document.removeEventListener('drop', guardPageDrop)
})
</script>
