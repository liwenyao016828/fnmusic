<template>
  <PageShell>
    <div class="space-y-4">
      <InlineNotice v-if="notice" :text="notice" :tone="noticeOk ? 'ok' : 'error'" :log-link="!noticeOk" />

      <!-- 2026-11-25 用户口径（参照 magpie）：「设置项按分类组织…页面只负责显示对应的设置」。
           分类入口不在这张页面里 —— 它在侧栏左下角那颗「设置」按钮弹出的框里
           （见 App.vue 的 settingsPop），这里只渲染当前分类下的设置块。
           新增设置块时：写块本身 → 加 v-if="inGroup('块键')" → 在 GROUPS 里给某个分类登记块键。 -->
      <!-- 窄屏没有侧栏，也就没有左下角那颗按钮弹出的分类框 —— 这里给一条横向 chips 兜底。
           桌面端（sm 以上）隐藏：分类只在侧栏那个框里选，页面保持干净。 -->
      <div class="-mx-1 flex gap-1 overflow-x-auto pb-0.5 sm:hidden">
        <button
          v-for="g in SETTINGS_GROUPS"
          :key="g.id"
          type="button"
          class="ys-press shrink-0 rounded-full border px-2.5 py-1 text-[12px] font-medium transition-colors"
          :class="settingsGroup === g.id
            ? 'border-emerald-500/35 bg-[var(--ys-accent-soft)] text-[var(--ys-accent)]'
            : 'border-[var(--ys-border)] bg-white text-[var(--ys-text-muted)]'"
          @click="pickMobileGroup(g.id)"
        >{{ g.name }}</button>
      </div>

      <div class="space-y-4">

      <!-- ① 外观（2026-10-29 新增：主题色）
           四套强调色：钴蓝（默认）/ 青玉（改版前的老品牌色）/ 樱粉 / 石墨灰。
           选中的色块用**白底 + 强调色描边 + 强调色勾**表示，不用彩色填充 ——
           这是飞牛的口径（选中态是「底色淡彩 + 描边」，不是一整块重色）。
           改完立刻生效：主题只是 html 的 data-theme，全站按钮/图标/描边一起变。 -->
      <DisclosureSection
        v-if="inGroup('appearance')"
        :open="openKey === 'appearance'"
        @toggle="toggleSection('appearance')"
        :summary="themeSummary"
        :icon="Palette"
        title="外观"
        hint="换整站的强调色：主按钮、图标、描边、进度条、选中行底都会跟着变。立即生效，并保存在这台设备上。"
      >
        <div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <button
            v-for="t in themeList"
            :key="t.id"
            type="button"
            class="rounded-xl border p-3 text-left transition"
            :class="themeId === t.id
              ? 'border-[var(--ys-accent)] bg-[var(--ys-accent-soft)]'
              : 'border-[var(--ys-border)] bg-white hover:border-[var(--ys-border-strong)]'"
            @click="pickTheme(t.id)"
          >
            <span class="flex items-center gap-2">
              <span
                class="h-5 w-5 shrink-0 rounded-full border"
                :style="{ background: t.color, borderColor: themeId === t.id ? 'transparent' : 'rgba(0,0,0,0.08)' }"
              />
              <span class="text-[13px] font-medium text-[var(--ys-text)]">{{ t.label }}</span>
              <span
                v-if="themeId === t.id"
                class="ml-auto text-[11px] font-medium text-[var(--ys-accent)]"
              >使用中</span>
            </span>
            <span v-if="t.hint" class="mt-1 block text-[11px] leading-relaxed text-[var(--ys-text-muted)]">{{ t.hint }}</span>
          </button>
        </div>
      </DisclosureSection>

      <!-- ② 下载音质
           小节简介统一走 SectionCard 的 subTitle（2026-10-18 用户口径：「去掉简介」，改成悬浮可见）。
           原来那句里还写着 Markdown 的 ** 星号，页面会照原样显示 —— 顺手去掉。 -->
      <DisclosureSection
        v-if="inGroup('quality')"
        :open="openKey === 'quality'"
        @toggle="toggleSection('quality')"
        :summary="qualitySummary"
        :icon="AudioLines"
        title="下载音质"
        hint="三选一：跟随页面 = 下载时页面选哪档就要哪档（缺档自动降级）；仅下载最高 = 只要无损，拿不到就报缺档；自动降档 = 一律先要无损，拿不到就用平台实际有的那一档。"
      >
        <!--
          2026-10-30 重构：用户口径「下载音质中，只需要三个选择，一个是跟随
          页面设置，一个是仅下载最高，一个是自动降档」—— 原来的「跟随/无损/
          320K + 拿不到目标音质时」两个控件合并成一个三选一。
        -->
        <div class="grid gap-2 sm:grid-cols-3">
          <button
            v-for="o in qualityOptions"
            :key="o.value"
            type="button"
            class="rounded-xl border p-3 text-left transition"
            :class="qualityValue === o.value
              ? 'border-emerald-500/40 bg-[var(--ys-accent-soft)]'
              : 'border-[var(--ys-border)] bg-white hover:border-[var(--ys-border-strong)]'"
            :title="o.desc"
            @click="saveQuality(o.value)"
          >
            <div class="text-[13px] font-medium text-[var(--ys-text)]">{{ o.label }}</div>
            <div class="mt-1 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">{{ o.desc }}</div>
          </button>
        </div>
      </DisclosureSection>

      <!-- ⑥ 取音渠道（需求 m02588）：数组顺序=优先级，改动即存 -->
      <DisclosureSection
        v-if="inGroup('channels')"
        :open="openKey === 'channels'"
        @toggle="toggleSection('channels')"
        :summary="channelsSummary"
        :icon="Route"
        title="取音渠道"
        hint="同档位不换源：三条渠道拿到的实际音质相同时，用原生那条（更稳、封面标签更全）。这里的顺序决定的是『谁先去拿到更高音质』，不是『一定要用第三方链接』。洛雪一次探测可能要几十秒，慢是正常的。勾选超过 8 个时，洛雪按实测成功率自动挑前 8 个问（可在配置里改 lx_scripts_limit / 关掉 lx_scripts_auto）。"
      >
        <div class="overflow-hidden rounded-[var(--ys-radius-control)] border border-[var(--ys-border)] bg-white">
          <TransitionGroup tag="div" name="chan">
            <div
              v-for="c in channelRows"
              :key="c.id"
              class="flex items-center gap-2.5 border-b border-[var(--ys-border)] px-3 py-2.5 last:border-b-0"
            >
              <div class="min-w-0 flex-1" :class="c.checked ? '' : 'opacity-55'">
                <div class="flex items-center gap-1.5">
                  <span class="text-[13px] font-medium text-[var(--ys-text)]">{{ c.name }}</span>
                  <span
                    v-if="c.checked"
                    class="ys-num rounded-[8px] bg-[var(--ys-surface-sunken)] px-1.5 py-0.5 text-[10px] text-[var(--ys-text-muted)]"
                  >{{ c.rank }}</span>
                  <!-- 当前选中的洛雪音源：多选=轮询 / 单选=简称 / 未选=未选择（需求 m04229） -->
                  <span
                    v-if="c.id === 'lx'"
                    class="shrink-0 rounded-[8px] bg-[var(--ys-surface-sunken)] px-1.5 py-0.5 text-[10px] text-[var(--ys-text-muted)]"
                    :class="{ 'text-[var(--ys-accent)]': lxScripts.length > 0 }"
                    :title="lxSourceTitle"
                  >{{ lxSourceLabel }}</span>
                </div>
                <div class="mt-0.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">{{ c.desc }}</div>
              </div>
              <div class="flex shrink-0 items-center gap-1">
                <button
                  type="button"
                  class="ys-press grid h-6 w-6 place-items-center rounded-[8px] border border-[var(--ys-border)] text-[var(--ys-text-muted)] transition-colors hover:border-[var(--ys-border-strong)] disabled:pointer-events-none disabled:opacity-30"
                  :disabled="!c.checked || c.rank <= 1"
                  title="上移（提高优先级）"
                  @click="moveChannel(c.id, -1)"
                >
                  <ChevronUp class="h-3.5 w-3.5" :stroke-width="2" />
                </button>
                <button
                  type="button"
                  class="ys-press grid h-6 w-6 place-items-center rounded-[8px] border border-[var(--ys-border)] text-[var(--ys-text-muted)] transition-colors hover:border-[var(--ys-border-strong)] disabled:pointer-events-none disabled:opacity-30"
                  :disabled="!c.checked || c.rank >= channels.length"
                  title="下移（降低优先级）"
                  @click="moveChannel(c.id, 1)"
                >
                  <ChevronDown class="h-3.5 w-3.5" :stroke-width="2" />
                </button>
                <input
                  type="checkbox"
                  class="ml-1 h-4 w-4 shrink-0 accent-[var(--ys-accent)]"
                  :checked="c.checked"
                  title="是否参与取音"
                  @change="toggleChannel(c.id)"
                />
              </div>
            </div>
          </TransitionGroup>
        </div>
      </DisclosureSection>

      <!-- ② 文件命名 -->
      <DisclosureSection
        v-if="inGroup('naming')"
        :open="openKey === 'naming'"
        @toggle="toggleSection('naming')"
        :summary="namingSummary"
        :icon="FileAudio"
        title="曲库文件命名"
        hint="影响新下载的文件名。已经躺在曲库里的文件不会被改名（改名会让飞牛当成新歌重新扫描一遍）。"
      >
        <div class="grid gap-2 sm:grid-cols-2">
          <button
            v-for="o in namingOptions"
            :key="o.value"
            type="button"
            class="rounded-xl border p-3 text-left transition"
            :class="namingValue === o.value
              ? 'border-emerald-500/40 bg-[var(--ys-accent-soft)]'
              : 'border-[var(--ys-border)] bg-white hover:border-[var(--ys-border-strong)]'"
            @click="saveNaming(o.value)"
          >
            <div class="text-[13px] font-medium text-[var(--ys-text)]">{{ o.label }}</div>
            <div class="mt-1 rounded-lg bg-[var(--ys-surface-sunken)] px-2 py-1.5 font-mono text-[11px] text-[var(--ys-text-muted)]">{{ o.sample }}</div>
          </button>
        </div>
      </DisclosureSection>

      <!-- ⑦½ 命名解析规则（2026-10-29 从「补全整理 → 歌名修复」搬来）
           「文件名解析 / 命名解析」是**配置**不是操作 —— 它们决定「文件名怎么拆成
           歌名 + 歌手」，一次设好长期生效，跟设置页其他小节同一性质。
           放在整理页里，用户每次修歌名都要穿过一屏配置才够到「扫描歌名」。
           组件自包含（自己拉规则 / 试算 / 生成 / 保存），见 NameRulesPanel.vue。 -->
      <DisclosureSection
        v-if="inGroup('namerules')"
        :open="openKey === 'namerules'"
        @toggle="toggleSection('namerules')"
        :summary="nameRulesSummary"
        :icon="FileSearch"
        title="命名解析规则"
        hint="决定「文件名怎么拆成歌名 + 歌手」。规则命中时不再调用 AI（省钱、可预期、可手改）；修歌名修不准时，先来这里把规则补上。"
      >
        <NameRulesPanel />
      </DisclosureSection>

      <!-- 这里设置的是飞牛音乐官方页面中注入的面板，不是曲率自己的 AI 助手。
           曲率助手的模型、执行模式和能力仍在「账号连接 / 助手」里设置。 -->
      <DisclosureSection
        v-if="inGroup('injectedpanel')"
        :open="openKey === 'injectedpanel'"
        @toggle="toggleSection('injectedpanel')"
        :summary="injectedPanelSummary"
        :icon="Sparkles"
        title="飞牛音乐 AI 面板"
        hint="设置飞牛音乐页面里的曲率 AI 面板：是否显示面板，以及面板中保留哪些功能。曲率自己的 AI 助手不受这里影响。"
      >
        <InlineNotice :text="injectedPanelError || chartInject.error.value" tone="error" log-link />
        <div class="divide-y divide-[var(--ys-border)] rounded-xl border border-[var(--ys-border)] bg-white px-3">
          <div class="flex items-start justify-between gap-3 py-3">
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <span class="text-[13px] font-medium text-[var(--ys-text)]">在飞牛音乐显示 AI 面板</span>
                <span class="rounded-full border px-1.5 py-0.5 text-[10px]" :class="injectedPanelEnabled ? 'border-emerald-200 bg-emerald-50 text-emerald-600' : 'border-[var(--ys-border)] text-gray-500'">{{ injectedPanelEnabled ? '已开启' : '已关闭' }}</span>
              </div>
              <p class="mt-0.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">关闭后飞牛音乐官方页面不再注入面板，不改动其他接管功能。</p>
            </div>
            <button
              type="button"
              role="switch"
              aria-label="在飞牛音乐显示 AI 面板"
              :aria-checked="injectedPanelEnabled ? 'true' : 'false'"
              :disabled="chartInject.busy"
              class="relative h-6 w-11 shrink-0 rounded-full transition-colors disabled:opacity-50"
              :class="injectedPanelEnabled ? 'bg-emerald-600' : 'bg-black/[0.12]'"
              @click="toggleInjectedPanel"
            ><span class="absolute left-0.5 top-0.5 h-5 w-5 rounded-full bg-white shadow transition-transform" :class="injectedPanelEnabled ? 'translate-x-5' : ''" /></button>
          </div>
          <div v-for="feature in injectedPanelFeatures" :key="feature.key" class="flex items-start justify-between gap-3 py-3">
            <div class="min-w-0">
              <div class="text-[13px] font-medium text-[var(--ys-text)]">{{ feature.label }}</div>
              <p class="mt-0.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">{{ feature.desc }}</p>
            </div>
            <button
              type="button"
              role="switch"
              :aria-label="feature.label"
              :aria-checked="feature.enabled ? 'true' : 'false'"
              :disabled="injectedPanelSaving || !injectedPanelEnabled"
              class="relative h-6 w-11 shrink-0 rounded-full transition-colors disabled:opacity-50"
              :class="feature.enabled ? 'bg-emerald-600' : 'bg-black/[0.12]'"
              @click="toggleInjectedFeature(feature.key)"
            ><span class="absolute left-0.5 top-0.5 h-5 w-5 rounded-full bg-white shadow transition-transform" :class="feature.enabled ? 'translate-x-5' : ''" /></button>
          </div>
        </div>
        <p class="mt-2 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">保存后刷新飞牛音乐页面生效；已打开的面板可在下次展开时读取功能设置。默认全部开启。</p>
      </DisclosureSection>

      <!-- ⑧ 存储目录 -->
      <DisclosureSection
        v-if="inGroup('dirs')"
        :open="openKey === 'dirs'"
        @toggle="toggleSection('dirs')"
        :summary="dirsSummary"
        :icon="FolderCog"
        title="存储目录"
        hint="缓存目录放的是「边听边存」的暂存档与试听滚动缓存，可以单独放一块盘。两个目录不得相同、也不得互为父子（清理缓存会连成品一起删掉）。"
      >
        <!--
          授权提示条（2026-10-31 用户原话）：「飞牛桌面点开曲率 → 顶部应出现琥珀提示条 →
          点『授权目录』→ 应弹出飞牛文件选择器。」

          为什么这里还要一条（App.vue 顶部已经有一条 FnosAuthNotice）：
          顶部那条是「全应用级」的引导，用户进了设置页往往已经把它滑出视野；而
          「目录」这一块正是他要配的东西 —— 就在输入框上方说一句「还没有授权任何目录，
          点这里选一个」，比让他回头找顶部那条有效得多。

          显隐口径：只在「确实没有授权目录」时出现（shouldPrompt），授权成功后**静默**
          （用户偏好：成功态不打扰）。这条不做可关闭 —— 关掉以后用户就再也找不到入口。
        -->
        <div
          v-if="showAuthBar"
          class="mb-3 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-amber-200 bg-amber-50 px-3 py-2 text-[12px] text-amber-800"
        >
          <span class="min-w-0 flex-1 leading-relaxed">
            曲率还没有被授权访问任何音乐目录。点「授权目录」用飞牛的文件选择器选一个文件夹，选完就能直接用。
          </span>
          <button
            type="button"
            class="shrink-0 rounded-lg bg-amber-600 px-2.5 py-1 text-[12px] font-medium text-white hover:bg-amber-700 disabled:opacity-60"
            :disabled="grantingDir"
            @click="grantDirFromBar"
          >{{ grantingDir ? '等待选择…' : '授权目录' }}</button>
          <!-- 兜底口子：宿主选择器在部分版本/窗口里弹不出来时，官方「本应用设置页」是
               唯一能手动加授权目录的地方（见 services/trimHost.openAppSetting）。 -->
          <button
            type="button"
            class="shrink-0 rounded-lg border border-amber-300 bg-white/70 px-2.5 py-1 text-[12px] font-medium text-amber-800 hover:bg-white disabled:opacity-60"
            :disabled="grantingDir"
            @click="openAppSettingPage"
          >打开应用设置</button>
          <span v-if="authBarMsg" class="basis-full text-[11px] leading-relaxed text-amber-700/90">{{ authBarMsg }}</span>
        </div>

        <div class="grid gap-3 sm:grid-cols-2">
          <label class="block">
            <span class="text-[12px] font-medium text-gray-700">下载目录（曲库）</span>
            <div class="mt-1 flex gap-2">
              <input
                v-model.trim="downloadDir"
                type="text"
                spellcheck="false"
                placeholder="/vol1/Music"
                class="w-full rounded-xl border border-[var(--ys-line-control)] px-3 py-2 text-[13px] focus:border-emerald-500 focus:outline-none"
              />
              <!-- 用户 2026-10-25：不要「必须手输」，点一下就能选。
                   2026-10-31 起点这里**先弹飞牛的文件选择器**，宿主不在（普通浏览器）
                   才退回曲率自绘的目录树 —— 见 chooseDirFor 的注释。 -->
              <button
                type="button"
                class="shrink-0 rounded-xl border border-emerald-200 bg-emerald-50 px-3 text-[12px] font-medium text-emerald-600 hover:bg-emerald-50 disabled:opacity-60"
                :disabled="pickingDir === 'download'"
                @click="chooseDirFor('download')"
              >{{ pickingDir === 'download' ? '等待选择…' : '选择' }}</button>
            </div>
          </label>
          <label class="block">
            <span class="text-[12px] font-medium text-gray-700">缓存目录（留空 = 默认位置）</span>
            <div class="mt-1 flex gap-2">
              <input
                v-model.trim="cacheDir"
                type="text"
                spellcheck="false"
                placeholder="/vol2/MediaCache"
                class="w-full rounded-xl border border-[var(--ys-line-control)] px-3 py-2 text-[13px] focus:border-emerald-500 focus:outline-none"
              />
              <button
                type="button"
                class="shrink-0 rounded-xl border border-emerald-200 bg-emerald-50 px-3 text-[12px] font-medium text-emerald-600 hover:bg-emerald-50 disabled:opacity-60"
                :disabled="pickingDir === 'cache'"
                @click="chooseDirFor('cache')"
              >选择</button>
              <button
                type="button"
                class="shrink-0 rounded-xl border border-[var(--ys-border)] px-3 text-[12px] text-gray-600 hover:border-[var(--ys-line-control)]"
                title="回到默认位置（跟下载目录同卷，提升是 rename，不跨盘）"
                @click="cacheDir = ''"
              >恢复默认</button>
            </div>
          </label>
          <!-- 日志落盘（2026-11-01 用户 m00938：「出了问题必须能追查」）。
               旧版是「留空 = 不落盘，重启即清空」——默认关，等于出事时现场已经没了。
               现在默认开、写到 <数据目录>/logs，这里只做三件事：开关、换目录、看实际写到哪。 -->
          <div class="block sm:col-span-2 rounded-xl border border-[var(--ys-border)] px-3 py-2.5">
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <div class="flex items-center gap-2">
                  <span class="text-[13px] font-medium text-[var(--ys-text)]">运行日志落盘</span>
                  <span :class="['text-[10px] px-1.5 py-0.5 rounded-full border font-mono',
                                 logDiskOn ? 'border-emerald-200 bg-emerald-50 text-emerald-600' : 'border-[var(--ys-border)] text-gray-500']">
                    {{ logDiskOn ? '已开启' : '已关闭' }}
                  </span>
                </div>
                <p class="mt-0.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">
                  播放取链、下载成败、任务起止等都会追加写进日志文件，重启不丢，出问题能回查。
                  <span class="text-gray-500">按 20MB 自动轮转，只留最近两代。直链只记域名，不记签名。</span>
                </p>
              </div>
              <button
                role="switch"
                :aria-checked="logDiskOn ? 'true' : 'false'"
                :disabled="savingLogCfg"
                @click="toggleLogDisk"
                :class="['relative w-11 h-6 rounded-full transition-colors shrink-0 disabled:opacity-50',
                         logDiskOn ? 'bg-emerald-600' : 'bg-black/[0.12]']">
                <span :class="['absolute top-0.5 left-0.5 w-5 h-5 rounded-full bg-white shadow transition-transform',
                               logDiskOn ? 'translate-x-5' : '']" />
              </button>
            </div>
            <div v-if="logDiskOn" class="mt-2">
              <span class="text-[12px] font-medium text-gray-700">日志目录（留空 = 默认位置）</span>
              <div class="mt-1 flex flex-wrap gap-2">
                <input
                  v-model.trim="logDir"
                  type="text"
                  spellcheck="false"
                  placeholder="默认：应用数据目录下的 logs"
                  class="w-full min-w-0 flex-1 rounded-xl border border-[var(--ys-line-control)] px-3 py-2 text-[13px] focus:border-emerald-500 focus:outline-none"
                />
                <button
                  type="button"
                  class="shrink-0 rounded-xl border border-emerald-200 bg-emerald-50 px-3 text-[12px] font-medium text-emerald-600 hover:bg-emerald-50 disabled:opacity-60"
                  :disabled="pickingDir === 'log'"
                  @click="chooseDirFor('log')"
                >选择</button>
                <button
                  type="button"
                  class="shrink-0 rounded-xl border border-[var(--ys-border)] px-3 text-[12px] text-gray-600 hover:border-[var(--ys-line-control)]"
                  title="回到默认位置（应用数据目录下的 logs）"
                  @click="logDir = ''"
                >恢复默认</button>
                <button
                  type="button"
                  class="shrink-0 rounded-xl bg-emerald-600 px-3 text-[12px] font-medium text-white hover:bg-emerald-700 disabled:opacity-50"
                  :disabled="savingLogCfg"
                  @click="saveLogDir"
                >{{ savingLogCfg ? '保存中…' : '保存目录' }}</button>
              </div>
              <!-- 实际写到哪：以服务端回的路径为准，不猜。用户换过目录、或写不进去回落时，
                   这里是他唯一能确认「我的日志到底在哪」的地方。 -->
              <span v-if="logEffective" class="mt-1 block break-all font-mono text-[11px] text-[var(--ys-text-muted)]">
                实际写入：{{ logEffective }}
              </span>
            </div>
            <span v-if="logError" class="mt-1 block text-[12px] text-red-500">{{ logError }}</span>
          </div>
        </div>
        <div class="mt-3 flex flex-wrap items-center gap-3">
          <button
            type="button"
            class="rounded-xl bg-emerald-600 px-4 py-2 text-[13px] font-medium text-white hover:bg-emerald-700 disabled:opacity-50"
            :disabled="savingDirs"
            @click="saveDirs"
          >{{ savingDirs ? '保存中…' : '保存目录' }}</button>
          <span v-if="dirError" class="text-[12px] text-red-500">{{ dirError }}</span>
        </div>
        <!-- 2026-10-31 收敛：这里原来是一整块绿色的「用飞牛的文件选择器选曲库目录」，
             和上面三个「选择」按钮做的是同一件事，只是绕了一层。用户原话是
             「用和点击选择后可以不需要出我自己的目录选择器了，直接用飞牛的文件选择器」，
             所以现在「选择」按钮直接弹飞牛选择器（见 chooseDirFor），这块不再需要按钮，
             只留一句说明 —— 否则用户面对两组入口，会以为其中一组是「高级」用法。
             下面这行 trimPickMsg 是三个按钮共用的结果/失败说明。 -->
        <p v-if="trimPickMsg" class="mt-2 text-[11px] leading-relaxed" :class="trimPickBad ? 'text-red-500' : 'text-emerald-700'">
          {{ trimPickMsg }}
        </p>
        <NasDirPicker
          v-model:open="dirPicker.open"
          :title="dirPicker.field === 'log' ? '选择日志存储目录' : dirPicker.field === 'cache' ? '选择缓存目录' : '选择下载目录（曲库）'"
          :start="dirPicker.start"
          @pick="onPickDir"
        />
      </DisclosureSection>

      <!--
        下载调度与冷却（2026-11-26 用户三条：「冷却时间：页面中增加冷却时间展示；
        增加冷却设置」「下载顺序功能：新增下载顺序（调度策略）选项，支持轮询、随机、
        负载均衡三种方式」）。

        放在「取音渠道」之后：渠道决定「用哪些源」，这里决定「先问谁、撞墙后歇多久」，
        顺序上正好接得住。
      -->
      <DisclosureSection
        v-if="inGroup('scheduler')"
        :open="openKey === 'scheduler'"
        @toggle="toggleSection('scheduler')"
        :summary="schedulerSummary"
        :icon="Shuffle"
        title="下载调度与冷却"
        hint="调度只决定先问哪条渠道，不改变「同档位不换源」和音质阶梯；冷却按单个音源计，一个源被限流不会连累其他源。"
      >
        <div class="space-y-4">
          <!-- 下载顺序（调度策略） -->
          <div>
            <div class="mb-1.5 text-[12px] font-medium text-[var(--ys-text)]">下载顺序</div>
            <div class="grid gap-2 sm:grid-cols-4">
              <button
                v-for="o in strategyOptions"
                :key="o.value"
                type="button"
                class="rounded-xl border p-2.5 text-left transition"
                :class="strategyValue === o.value
                  ? 'border-emerald-500/40 bg-[var(--ys-accent-soft)]'
                  : 'border-[var(--ys-border)] bg-white hover:border-[var(--ys-border-strong)]'"
                :title="o.desc"
                @click="saveStrategy(o.value)"
              >
                <div class="text-[12.5px] font-medium text-[var(--ys-text)]">{{ o.label }}</div>
                <div class="mt-1 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">{{ o.desc }}</div>
              </button>
            </div>
            <p class="mt-1.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">
              每首歌会按这个策略排出尝试顺序；单条任务内的候选仍然按音质档位排序，不会为了「换个源」把无损让给 320k。
            </p>
          </div>

          <!-- 音源冷却 -->
          <div class="border-t border-[var(--ys-border)] pt-3">
            <div class="flex flex-wrap items-center gap-2">
              <div class="text-[12px] font-medium text-[var(--ys-text)]">音源冷却</div>
              <button
                type="button"
                role="switch"
                :aria-checked="cooldownOn ? 'true' : 'false'"
                class="relative h-5 w-9 shrink-0 rounded-full transition-colors"
                :class="cooldownOn ? 'bg-[var(--ys-accent)]' : 'bg-[var(--ys-border-strong)]'"
                :title="cooldownOn ? '点一下关闭冷却' : '点一下开启冷却'"
                @click="toggleCooldown()"
              >
                <span
                  class="absolute top-0.5 h-4 w-4 rounded-full bg-white shadow transition-all"
                  :class="cooldownOn ? 'left-[1.15rem]' : 'left-0.5'"
                />
              </button>
              <span class="text-[11px] text-[var(--ys-text-muted)]">{{ cooldownOn ? '已开启' : '已关闭（会一直重试同一个源）' }}</span>
            </div>
            <div class="mt-2 flex flex-wrap items-center gap-2" :class="cooldownOn ? '' : 'opacity-50'">
              <label class="text-[12px] text-[var(--ys-text)]" for="cooldown-seconds">冷却时长</label>
              <input
                id="cooldown-seconds"
                v-model.number="cooldownSec"
                type="number"
                min="15"
                max="1800"
                step="15"
                :disabled="!cooldownOn"
                class="w-20 rounded-[8px] border border-[var(--ys-border)] bg-white px-2 py-1 text-right text-[12px] tabular-nums"
                @change="saveCooldown(cooldownSec)"
              />
              <span class="text-[11px] text-[var(--ys-text-muted)]">秒</span>
              <button
                type="button"
                class="text-[11px] text-[var(--ys-accent)] underline-offset-2 hover:underline disabled:opacity-40"
                :disabled="!cooldownOn"
                @click="saveCooldown(60)"
              >恢复默认 60 秒</button>
            </div>
            <p class="mt-1.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">
              某个音源连续 2 次传输层失败（超时、限流、连接被断）就先歇一会儿，这段时间里它排到队尾、不再一条条撞；别的源不受影响。真结论（平台没这一档、曲目不可播）不计罚。
            </p>
          </div>
        </div>
      </DisclosureSection>

      <!-- 下载行为（v2.5.0 从旧「曲库管家 → 下载」标签搬来；四个开关行为原样未动） -->
      <DisclosureSection
        v-if="inGroup('behavior')"
        :open="openKey === 'behavior'"
        @toggle="toggleSection('behavior')"
        :summary="behaviorSummary"
        :icon="Download"
        title="下载行为"
        hint="这几个开关都真的控制行为（不放「点了没反应」的开关）：打开后对应的自动动作开始占磁盘和带宽。"
      >
        <div class="space-y-2">
          <div class="flex items-start justify-between gap-3 rounded-xl border border-[var(--ys-border)] bg-[var(--ys-surface-sunken)] px-3 py-2.5">
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <span class="text-[13px] font-medium text-[var(--ys-text)]">收藏自动下载并绑定本地</span>
                <span :class="['text-[10px] px-1.5 py-0.5 rounded-full border font-mono',
                               favAutoDownload ? 'border-emerald-200 bg-emerald-50 text-emerald-600' : 'border-[var(--ys-border)] text-gray-500']">
                  {{ favAutoDownload ? '已开启' : '已关闭' }}
                </span>
              </div>
              <p class="mt-0.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">
                收藏/加歌单的在线曲目会后台下到 NAS，之后听硬盘那份。
                <span class="text-amber-600">占磁盘和带宽（无损一首几十兆）。</span>
              </p>
            </div>
            <button
              role="switch"
              :aria-checked="favAutoDownload ? 'true' : 'false'"
              :disabled="favAutoBusy"
              @click="toggleFavAutoDownload"
              :class="['relative w-11 h-6 rounded-full transition-colors shrink-0 disabled:opacity-50',
                       favAutoDownload ? 'bg-emerald-600' : 'bg-black/[0.12]']">
              <span :class="['absolute top-0.5 left-0.5 w-5 h-5 rounded-full bg-white shadow transition-transform',
                             favAutoDownload ? 'translate-x-5' : '']" />
            </button>
          </div>

          <div class="flex items-start justify-between gap-3 rounded-xl border border-[var(--ys-border)] bg-[var(--ys-surface-sunken)] px-3 py-2.5">
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <span class="text-[13px] font-medium text-[var(--ys-text)]">边听边下</span>
                <span :class="['text-[10px] px-1.5 py-0.5 rounded-full border font-mono',
                               teeEnabled ? 'border-emerald-200 bg-emerald-50 text-emerald-600' : 'border-[var(--ys-border)] text-gray-500']">
                  {{ teeEnabled ? '已开启' : '已关闭' }}
                </span>
              </div>
              <p class="mt-0.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">
                边听边写进磁盘，整首播完提升进曲库。
                <span class="text-gray-500">半截文件会丢弃。</span>
              </p>
            </div>
            <button
              role="switch"
              :aria-checked="teeEnabled ? 'true' : 'false'"
              :disabled="teeBusy"
              @click="toggleTee"
              :class="['relative w-11 h-6 rounded-full transition-colors shrink-0 disabled:opacity-50',
                       teeEnabled ? 'bg-emerald-600' : 'bg-black/[0.12]']">
              <span :class="['absolute top-0.5 left-0.5 w-5 h-5 rounded-full bg-white shadow transition-transform',
                             teeEnabled ? 'translate-x-5' : '']" />
            </button>
          </div>

          <!-- 后台音质补强（v2.22，用户 2026-10-25 m00286）：
               「音质补强是不是有个自动补强？下载-自动记录里有个记录，但是我没法控制呢？
                增加相应的定时按钮，补强音质来源，音质。」-->
          <div class="rounded-xl border border-[var(--ys-border)] bg-[var(--ys-surface-sunken)] px-3 py-2.5">
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <div class="flex items-center gap-2">
                  <span class="text-[13px] font-medium text-[var(--ys-text)]">后台音质补强</span>
                  <span :class="['text-[10px] px-1.5 py-0.5 rounded-full border font-mono',
                                 upgrade.enabled ? 'border-emerald-200 bg-emerald-50 text-emerald-600' : 'border-[var(--ys-border)] text-gray-500']">
                    {{ upgrade.enabled ? (upgrade.running ? '运行中' : '已开启') : '已关闭' }}
                  </span>
                </div>
                <p class="mt-0.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">
                  把「收藏时各渠道都没给无损」的那批歌按节奏重试。
                  <span class="text-gray-500">这就是「自动记录」里那行「音质补强」。</span>
                </p>
              </div>
              <button
                role="switch"
                :aria-checked="upgrade.enabled ? 'true' : 'false'"
                :disabled="upgradeBusy"
                @click="toggleUpgrade"
                :class="['relative w-11 h-6 rounded-full transition-colors shrink-0 disabled:opacity-50',
                         upgrade.enabled ? 'bg-emerald-600' : 'bg-black/[0.12]']">
                <span :class="['absolute top-0.5 left-0.5 w-5 h-5 rounded-full bg-white shadow transition-transform',
                               upgrade.enabled ? 'translate-x-5' : '']" />
              </button>
            </div>

            <!-- 展开只在开启时出现：关着的时候排一排设置会让人以为它还在跑 -->
            <div v-if="upgrade.enabled" class="mt-2 space-y-2 border-t border-[var(--ys-border)] pt-2">
              <!-- 节奏 -->
              <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
                <span class="w-[68px] shrink-0 text-xs font-medium text-gray-700">节奏</span>
                <div class="flex flex-wrap items-center gap-1">
                  <button
                    v-for="o in UPGRADE_INTERVALS" :key="o.minutes"
                    type="button"
                    :disabled="upgradeBusy"
                    @click="saveUpgrade({ interval_minutes: o.minutes })"
                    :class="['ys-press rounded-full border px-2.5 py-1 text-[11px] transition-colors disabled:opacity-50',
                             upgrade.interval_minutes === o.minutes
                               ? 'border-emerald-200 bg-emerald-50 font-semibold text-emerald-600'
                               : 'border-[var(--ys-border)] bg-white text-gray-600']"
                  >{{ o.label }}</button>
                </div>
              </div>
              <!-- 一轮几首 -->
              <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
                <span class="w-[68px] shrink-0 text-xs font-medium text-gray-700">每轮</span>
                <div class="flex flex-wrap items-center gap-1">
                  <button
                    v-for="n in UPGRADE_BATCHES" :key="n"
                    type="button"
                    :disabled="upgradeBusy"
                    @click="saveUpgrade({ batch: n })"
                    :class="['ys-press rounded-full border px-2.5 py-1 text-[11px] transition-colors disabled:opacity-50',
                             upgrade.batch === n
                               ? 'border-emerald-200 bg-emerald-50 font-semibold text-emerald-600'
                               : 'border-[var(--ys-border)] bg-white text-gray-600']"
                  >{{ n }} 首</button>
                </div>
              </div>
              <!-- 来源：与上面「收藏自动下载」共用同一套取音渠道，所以这里给的是入口不是第二份勾选 -->
              <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
                <span class="w-[68px] shrink-0 text-xs font-medium text-gray-700">来源</span>
                <span class="min-w-0 flex-1 text-[11px] leading-relaxed text-gray-600">{{ channelsSummary }}</span>
                <button
                  type="button"
                  class="ys-press shrink-0 rounded-full border border-[var(--ys-border)] bg-white px-2.5 py-1 text-[11px] text-gray-600"
                  title="取音渠道只有一份设置：补强与收藏自动下载用的是同一串渠道"
                  @click="jumpSection('channels')"
                >改渠道</button>
              </div>
              <!-- 目标档位：同上，共用「下载音质」 -->
              <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
                <span class="w-[68px] shrink-0 text-xs font-medium text-gray-700">目标</span>
                <span class="min-w-0 flex-1 text-[11px] leading-relaxed text-gray-600">
                  {{ upgradeQualityLabel }}<span v-if="upgrade.quality !== 'highest'" class="text-amber-600">（不是 highest：后台不会去追无损）</span>
                </span>
                <button
                  type="button"
                  class="ys-press shrink-0 rounded-full border border-[var(--ys-border)] bg-white px-2.5 py-1 text-[11px] text-gray-600"
                  @click="jumpSection('quality')"
                >改音质</button>
              </div>
              <!-- 再试一次 / 立即补一轮 -->
              <div class="flex flex-wrap items-center gap-2 pt-0.5">
                <button
                  type="button"
                  class="ys-press rounded-full bg-emerald-600 px-3 py-1 text-[11px] font-semibold text-white disabled:opacity-50"
                  :disabled="upgradeBusy"
                  title="不管 24 小时冷却，现在就把欠得最久的那几首再试一遍"
                  @click="runUpgrade(true)"
                >立即补一轮</button>
                <button
                  type="button"
                  class="ys-press rounded-full border border-[var(--ys-border)] bg-white px-3 py-1 text-[11px] text-gray-600 disabled:opacity-50"
                  :disabled="upgradeBusy"
                  title="只补「本来就该补」的那批，不给刚失败过的再打电话"
                  @click="runUpgrade(false)"
                >按计划补</button>
                <span class="text-[11px] text-[var(--ys-text-aux)]">{{ upgradePendingText }}</span>
              </div>
              <p v-if="upgrade.note" class="text-[11px] text-emerald-600">{{ upgrade.note }}</p>
            </div>
          </div>

          <div class="rounded-xl border border-[var(--ys-border)] bg-[var(--ys-surface-sunken)] px-3 py-2.5">
            <div class="flex items-center justify-between gap-3">
              <div class="min-w-0">
                <span class="text-[13px] font-medium text-[var(--ys-text)]">下载时附带</span>
                <p class="mt-0.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">
                  只影响曲率触发的下载。<span class="text-amber-600">缺省都是开</span>。
                </p>
              </div>
            </div>
            <div class="mt-2 space-y-2 border-t border-[var(--ys-border)] pt-2">
              <div class="flex items-start justify-between gap-3">
                <div class="min-w-0">
                  <div class="text-xs font-medium text-gray-700">歌词</div>
                  <p class="mt-0.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">
                    内嵌进标签，另写同名 <code class="font-mono">.lrc</code>。
                  </p>
                </div>
                <button
                  role="switch"
                  :aria-checked="lyricAutoDownload ? 'true' : 'false'"
                  :disabled="lyricBusy"
                  @click="toggleLyric"
                  :class="['relative w-11 h-6 rounded-full transition-colors shrink-0 disabled:opacity-50',
                           lyricAutoDownload ? 'bg-emerald-600' : 'bg-black/[0.12]']">
                  <span :class="['absolute top-0.5 left-0.5 w-5 h-5 rounded-full bg-white shadow transition-transform',
                                 lyricAutoDownload ? 'translate-x-5' : '']" />
                </button>
              </div>
              <div class="flex items-start justify-between gap-3">
                <div class="min-w-0">
                  <div class="text-xs font-medium text-gray-700">封面内嵌</div>
                  <p class="mt-0.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">
                    写进文件标签，否则飞牛里没封面。
                  </p>
                </div>
                <button
                  role="switch"
                  :aria-checked="coverEmbed ? 'true' : 'false'"
                  :disabled="coverBusy"
                  @click="toggleCover"
                  :class="['relative w-11 h-6 rounded-full transition-colors shrink-0 disabled:opacity-50',
                           coverEmbed ? 'bg-emerald-600' : 'bg-black/[0.12]']">
                  <span :class="['absolute top-0.5 left-0.5 w-5 h-5 rounded-full bg-white shadow transition-transform',
                                 coverEmbed ? 'translate-x-5' : '']" />
                </button>
              </div>
            </div>
          </div>
        </div>
      </DisclosureSection>

      <!-- ⑩ 每日推荐预构建（2026-11-25 新增）
           为什么需要这一项：每日推荐的曲目是现搜现算的，一天里第一次打开要等几秒
           才看到歌单。打开预构建后，应用会在每天固定钟点（默认 5 点）把「最近在用
           应用的人」的日推先算好放进缓存，早上打开就是现成的。

           口径：**缺省关**。预构建是替用户提前花上游配额与 LLM 配额，必须显式打开；
           钟点只收 1–23（0 在配置里表示「没设过」）。保存走 /api/daily/prebuild，
           而不是 /api/config —— 后者只落盘，不会重排常驻循环的定时器。 -->
      <DisclosureSection
        v-if="inGroup('daily')"
        :open="openKey === 'daily'"
        @toggle="toggleSection('daily')"
        :summary="dailyPrebuildSummary"
        :icon="Sparkles"
        title="每日推荐预构建"
        hint="在每天的固定钟点提前把「每日推荐」算好，早上打开就是现成的歌单。会提前花掉一点上游配额，所以默认关闭。"
      >
        <div class="space-y-3">
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="text-xs font-medium text-gray-700">每天提前算好</div>
              <p class="mt-0.5 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">
                只算最近用过应用的人各自的日推；当天已经算过就跳过。
              </p>
            </div>
            <button
              role="switch"
              :aria-checked="dailyPrebuild.enabled ? 'true' : 'false'"
              :disabled="dailyBusy"
              @click="toggleDailyPrebuild"
              :class="['relative h-6 w-11 shrink-0 rounded-full transition-colors disabled:opacity-50',
                       dailyPrebuild.enabled ? 'bg-emerald-600' : 'bg-black/[0.12]']"
            >
              <span :class="['absolute left-0.5 top-0.5 h-5 w-5 rounded-full bg-white shadow transition-transform',
                             dailyPrebuild.enabled ? 'translate-x-5' : '']" />
            </button>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <span class="text-xs font-medium text-gray-700">每天</span>
            <select
              :value="dailyPrebuild.hour"
              :disabled="dailyBusy || !dailyPrebuild.enabled"
              class="ys-input h-8 w-[92px] text-[12px]"
              @change="saveDailyHour($event.target.value)"
            >
              <option v-for="h in 23" :key="h" :value="h">{{ h }}:00</option>
            </select>
            <span class="text-[11px] text-[var(--ys-text-muted)]">
              {{ dailyPrebuild.enabled
                ? (dailyPrebuild.running ? '定时任务在跑' : '定时任务没在跑（重启后生效）')
                : '打开后按设定钟点自动执行' }}
            </span>
          </div>
          <p v-if="dailyError" class="text-[11px] leading-relaxed text-[var(--ys-danger)]">{{ dailyError }}</p>
        </div>
      </DisclosureSection>

      <!-- ⑨ 列表显示（2026-11-04 新增：网格列表每行几张卡）
           偏好键 fn_list_columns（服务端 ui_prefs.json 优先，localStorage 兜底，
           与 nas_page_size 同口径）。消费方是发现页歌单和榜单卡片网格，
           见 services/listColumns.js。本地曲库是曲目表格，不在本项范围内。 -->
      <DisclosureSection
        v-if="inGroup('listdisplay')"
        :open="openKey === 'listdisplay'"
        @toggle="toggleSection('listdisplay')"
        :summary="listDisplaySummary"
        :icon="LayoutGrid"
        title="列表显示"
        hint="发现歌单和榜单的卡片网格每行显示几张。选「自动」按屏幕宽度响应式排布；选定列数后各屏宽都按它排。"
      >
        <div class="grid gap-2 sm:grid-cols-3">
          <button
            v-for="o in columnOptions"
            :key="o.value"
            type="button"
            class="rounded-xl border p-3 text-left transition"
            :class="listColumnsValue === o.value
              ? 'border-emerald-500/40 bg-[var(--ys-accent-soft)]'
              : 'border-[var(--ys-border)] bg-white hover:border-[var(--ys-border-strong)]'"
            :title="o.desc"
            @click="saveListColumnsPref(o.value)"
          >
            <div class="text-[13px] font-medium text-[var(--ys-text)]">{{ o.label }}</div>
            <div class="mt-1 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">{{ o.desc }}</div>
          </button>
        </div>
        <p class="mt-3 text-[11px] leading-relaxed text-[var(--ys-text-muted)]">
          只影响卡片网格，不影响歌单详情里的曲目列表（那是单列行）。改完立即生效，
          各页面下次渲染即按新列数排。
        </p>
      </DisclosureSection>

      <!-- 版本更新：检查 GitHub Release、下载 fpk、自动安装。后端执行，前端只展示状态。 -->
      <UpdateCard v-if="inGroup('about')" />

      <!-- ③ 关于 / 导出日志：不再是一张「带图标方块」的卡（那套视觉语言属于内容分区），
           收尾信息用一个安静的信息块：版本一行 + 两个轻按钮。 -->
      <section v-if="inGroup('about')" class="mt-1 rounded-[var(--ys-radius-card)] border border-[var(--ys-border)] bg-[var(--ys-surface-sunken)] px-4 py-3.5 sm:px-5">
        <div class="flex flex-wrap items-center gap-x-5 gap-y-1 text-[11.5px] text-[var(--ys-text-muted)]">
          <span class="flex items-center gap-1.5">
            <Info class="h-3.5 w-3.5 text-[var(--ys-text-aux)]" :stroke-width="1.8" />
            曲率 <span class="font-mono">{{ version || '…' }}</span>
          </span>
          <span>自用；没有商用的取舍</span>
        </div>
        <div class="mt-2.5 flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="ys-press rounded-[8px] border border-[var(--ys-border)] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--ys-text-muted)] transition-colors hover:text-[var(--ys-text)] disabled:opacity-50"
            :disabled="exporting"
            :title="exportTitle"
            @click="exportLogs"
          >{{ exporting ? '打包中…' : '导出运行日志' }}</button>
          <button
            type="button"
            class="ys-press rounded-[8px] border border-[var(--ys-border)] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--ys-text-muted)] transition-colors hover:text-[var(--ys-text)]"
            title="查看软件功能、第三方音源与内容授权的使用说明"
            @click="emit('open-disclaimer')"
          >免责声明与合规</button>
          <!-- 2026-10-28：开放接口从「左上角品牌按钮」搬到这里（品牌按钮改成了 AI 助手入口） -->
          <button
            type="button"
            class="ys-press rounded-[8px] border border-[var(--ys-border)] bg-white px-3 py-1.5 text-[12px] font-medium text-[var(--ys-text-muted)] transition-colors hover:text-[var(--ys-text)]"
            title="查看供 AI 与外部程序调用的 HTTP 接口文档，一键复制 curl"
            @click="showApiModal = true"
          >开放接口</button>
          <span v-if="exportNote" class="text-[12px] text-[var(--ys-text-aux)]">{{ exportNote }}</span>
        </div>
      </section>

      </div>

      <!-- 开放接口弹窗：只在打开时挂载（ApiConsole 会拉一次接口目录，不必常驻） -->
      <ApiModal v-model="showApiModal" />

    </div>
  </PageShell>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import PageShell from './PageShell.vue'
import DisclosureSection from './DisclosureSection.vue'
// 2026-10-29：命名解析规则从「补全整理 → 歌名修复」搬来（配置不是操作）
import NameRulesPanel from './NameRulesPanel.vue'
import { AudioLines, ChevronDown, ChevronUp, Download, FileAudio, FileSearch, FolderCog, Info, LayoutGrid, Palette, Route, Shuffle, Sparkles } from 'lucide-vue-next'
import { ConfigAPI, DownloadAPI, LogsAPI, AppAPI, ChartInjectAPI, SourcesAPI, QualityAPI, DailyPrebuildAPI, DEFAULT_AUTO_DOWNLOAD_CHANNELS } from '../api/client'
import { QUALITY_MODE_OPTIONS, normalizeQualityMode } from '../services/qualityOverride'
import { THEMES, loadTheme, setTheme } from '../services/theme'
// 列表显示列数：纯逻辑（选项/归一化/类串），读写偏好在这边做（node --test 不加载 prefs）
import { COLUMN_OPTIONS, DEFAULT_COLUMNS, LIST_COLUMNS_KEY, normalizeColumns, columnSummary } from '../services/listColumns'
import { loadPref, savePref } from '../services/prefs'
import { fail, apiError } from '../services/userMsg'
import { SETTINGS_GROUPS, settingsGroup, setSettingsGroup } from '../services/settingsGroup'
import { navigateTo } from '../services/navBus'
import { logInfo } from '../services/appLog'
import InlineNotice from './InlineNotice.vue'
import NasDirPicker from './NasDirPicker.vue'
import UpdateCard from './UpdateCard.vue'
import ApiModal from './ApiModal.vue'
import { chooseDirectory, detectTrimHost, openAppSetting } from '../services/trimHost'
import { lastPick, loadAuthStatus, refreshAuthStatus, shouldPrompt } from '../services/fnosAuth'
import { chartInject, setUIInject } from '../services/chartInject'
import { normalizeUIPanelFeatures } from '../services/uiPanelFeatures'

/** 条款弹窗由 App.vue 持有（openDisclaimer），这里只负责把「想看条款」这件事报上去。 */
const emit = defineEmits(['open-disclaimer'])

/** 开放接口弹窗：本地状态即可（只有设置页自己会打开它）。 */
const showApiModal = ref(false)

// 成功/失败提示：沿用全局的 InlineNotice（AiSettingsPanel 同款），
// 不是弹 toast —— 本项目提示已经够多了，能就地显示就别再弹一层。
// 2026-10-19 渐进式披露：设置页默认全部收起，一次只展开一组 ——
// 版面只留「5 行摘要」，用户点哪行才长出哪块表单。
const openKey = ref('')
function toggleSection(k) {
  openKey.value = openKey.value === k ? '' : k
}

/**
 * 设置分类（2026-11-25 用户口径，参照 magpie：分类在侧栏左下角的弹框里选，
 * 「页面只负责显示对应的设置」）。
 *
 * 分类清单与「当前分类」在 services/settingsGroup.js —— App.vue 的弹框和这里共用它。
 * 这张表只回答一件事：某个分类下要渲染哪几块。新增设置块时：
 *   写块本身 → 加 v-if="inGroup('块键')" → 在下面某个分类里登记块键。
 */
const GROUP_KEYS = {
  general: ['appearance', 'listdisplay'],
  download: ['quality', 'channels', 'scheduler', 'behavior'],
  files: ['naming', 'namerules'],
  storage: ['dirs'],
  integration: ['injectedpanel'],
  recommend: ['daily'],
  // UpdateCard 与版本/免责声明/开放接口那条收尾信息块一起算「关于」。
  about: ['about'],
}
function inGroup(key) {
  return (GROUP_KEYS[settingsGroup.value] || []).includes(key)
}
// 窄屏 chips 用：选中即切（「日志」不是设置块，跳到 system 的日志那一段）。
function pickMobileGroup(id) {
  if (id === 'logs') {
    navigateTo('logs')
    return
  }
  setSettingsGroup(id)
}
// 换分类时把这一类的第一块展开：一页只有一两块，全收起等于让人多点一次。
watch(settingsGroup, (g) => {
  openKey.value = (GROUP_KEYS[g] || [])[0] || ''
})
onMounted(() => {
  openKey.value = (GROUP_KEYS[settingsGroup.value] || [])[0] || ''
  loadDailyPrebuild()
})

/* ── 外观（主题色，2026-10-29）────────────────────────────────────────
   主题是「整站强调色」，不是单个组件的状态，所以实现极薄：
   选中的 id → setTheme() → 写 html 的 data-theme + 存到服务端偏好，
   其余交给 CSS 变量（--ys-accent-* 一族）。
   这里只需要记住「当前是哪个」，好让色块显示选中态。 */
const themeList = THEMES
const themeId = ref(loadTheme())
const themeSummary = computed(() => {
  const t = themeList.find((x) => x.id === themeId.value)
  return t ? `强调色 · ${t.label}` : '强调色 · 钴蓝'
})
function pickTheme(id) {
  themeId.value = setTheme(id)
}
// 「跳到某个设置分组」而不是「切换」：从补强那块点「改渠道」时，目标分组可能
// 本来就没展开 —— 用 toggle 会出现「点了没反应」（它刚好是开着的就被关掉了）。
function jumpSection(k) {
  openKey.value = k
}

const qualitySummary = computed(() => {
  const o = qualityOptions.find((x) => x.value === qualityValue.value)
  return o ? o.label : '跟随页面设置'
})

/* ── 飞牛音乐注入面板（不是曲率自己的 AI 助手）────────────────────
   总开关与榜单段共用同一模块，两个入口看到的状态始终一致；
   子功能只发单个配置键，不覆盖用户同时修改的其他设置。 */
const injectedPanelSaving = ref(false)
const injectedPanelError = ref('')
const injectedPanelEnabled = computed(() => chartInject.uiInject.value)
const injectedPanelFeatures = computed(() => normalizeUIPanelFeatures(cfgRaw.value || {}))
const injectedPanelSummary = computed(() => {
  const off = injectedPanelFeatures.value.filter(feature => !feature.enabled).length
  return `${injectedPanelEnabled.value ? '面板已开启' : '面板已关闭'} · ${injectedPanelFeatures.value.length - off} 项功能`
})
async function toggleInjectedPanel() {
  injectedPanelError.value = ''
  await setUIInject(!injectedPanelEnabled.value)
  if (chartInject.error.value) injectedPanelError.value = chartInject.error.value
  else flash(injectedPanelEnabled.value ? '飞牛音乐 AI 面板已开启，刷新飞牛音乐页面生效' : '飞牛音乐 AI 面板已关闭，刷新飞牛音乐页面生效')
}
async function toggleInjectedFeature(key) {
  if (injectedPanelSaving.value) return
  const feature = injectedPanelFeatures.value.find(item => item.key === key)
  if (!feature) return
  const before = cfgRaw.value
  injectedPanelSaving.value = true
  injectedPanelError.value = ''
  cfgRaw.value = { ...before, [feature.configKey]: !feature.enabled }
  try {
    const res = await ConfigAPI.save({ [feature.configKey]: !feature.enabled })
    const bad = apiError(res)
    if (bad) throw new Error(bad)
    cfgRaw.value = res?.data || cfgRaw.value
    logInfo('设置', `飞牛音乐面板：${feature.label} → ${!feature.enabled ? '开启' : '关闭'}`)
    flash('面板功能已保存，刷新飞牛音乐页面生效')
  } catch (e) {
    cfgRaw.value = before
    injectedPanelError.value = fail('保存飞牛音乐面板设置', e)
  } finally {
    injectedPanelSaving.value = false
  }
}

/* ── 列表显示（列数，2026-11-04）──────────────────────────────────────
   偏好 fn_list_columns：字符串口径（与 nas_page_size 同款），
   归一化/类串在 services/listColumns.js（纯逻辑，node --test 可测）。 */
const columnOptions = COLUMN_OPTIONS
const listColumnsValue = ref(normalizeColumns(loadPref(LIST_COLUMNS_KEY, String(DEFAULT_COLUMNS)), DEFAULT_COLUMNS))
const listDisplaySummary = computed(() => columnSummary(listColumnsValue.value))
function saveListColumnsPref(value) {
  const n = normalizeColumns(value, DEFAULT_COLUMNS)
  if (n === listColumnsValue.value) return
  listColumnsValue.value = n
  savePref(LIST_COLUMNS_KEY, String(n))
  logInfo('设置', `列表列数 → ${n === 0 ? '自动' : `${n} 列`}`)
}

/* ── 每日推荐预构建（2026-11-25）──────────────────────────────────────
   走专用接口 /api/daily/prebuild，不走 ConfigAPI：那一条只落盘，不会让
   常驻循环重排定时器（改钟点要等重启才生效，用户会以为没存上）。
   缺省关：预构建是替用户提前花上游配额，必须显式打开。 */
const dailyPrebuild = ref({ enabled: false, hour: 5, running: false })
const dailyBusy = ref(false)
const dailyError = ref('')
const dailyPrebuildSummary = computed(() => {
  const d = dailyPrebuild.value
  return d.enabled ? `每天 ${d.hour}:00 提前算好` : '关闭（打开后早上打开即用）'
})
async function loadDailyPrebuild() {
  try {
    const res = await DailyPrebuildAPI.get()
    const d = res?.data
    if (d && typeof d === 'object') dailyPrebuild.value = { ...dailyPrebuild.value, ...d }
  } catch {
    // 静默：设置页主功能是别的，这一块读不到不该弹错
  }
}
async function saveDailyPrebuild(patch) {
  const prev = { ...dailyPrebuild.value }
  dailyPrebuild.value = { ...dailyPrebuild.value, ...patch }
  dailyBusy.value = true
  dailyError.value = ''
  try {
    const res = await DailyPrebuildAPI.save(patch)
    const bad = apiError(res)
    if (bad) {
      dailyPrebuild.value = prev
      dailyError.value = fail('保存每日推荐预构建', new Error(bad))
      return
    }
    const d = res?.data
    if (d && typeof d === 'object') dailyPrebuild.value = { ...prev, ...d }
    logInfo('设置', `每日推荐预构建 → ${dailyPrebuild.value.enabled ? `每天 ${dailyPrebuild.value.hour}:00` : '关闭'}`)
    flash('每日推荐预构建已保存')
  } catch (e) {
    dailyPrebuild.value = prev
    dailyError.value = fail('保存每日推荐预构建', e)
  } finally {
    dailyBusy.value = false
  }
}
function toggleDailyPrebuild() {
  if (dailyBusy.value) return
  return saveDailyPrebuild({ enabled: !dailyPrebuild.value.enabled })
}
function saveDailyHour(raw) {
  const h = Number(raw)
  if (!Number.isFinite(h) || h === dailyPrebuild.value.hour) return
  return saveDailyPrebuild({ hour: h })
}


const namingSummary = computed(() => {
  const o = namingOptions.find((x) => x.value === namingValue.value)
  return o ? o.sample || o.label : '默认命名'
})
const dirsSummary = computed(() => downloadDir.value || '默认位置')
// 命名解析规则小节：规则条数就是这个配置「有多重」的最好概括。
// NameRulesPanel 自己拉规则，父组件不知道条数 —— 所以这里给一句稳定的说明，
// 具体几条让用户点开看（比在这里再请求一次接口诚实）。
const nameRulesSummary = '自定义正则 · 命中时不调 AI'
const behaviorSummary = computed(() => {
  const on = []
  if (favAutoDownload.value) on.push('收藏自动下载')
  if (teeEnabled.value) on.push('边听边下')
  if (lyricAutoDownload.value) on.push('歌词')
  if (coverEmbed.value) on.push('封面')
  return on.length ? on.join(' · ') : '全部关闭'
})

const notice = ref('')
const noticeOk = ref(false)
let noticeTimer = null
function flash(msg, isError = false) {
  notice.value = msg || ''
  noticeOk.value = !isError
  if (noticeTimer) clearTimeout(noticeTimer)
  if (notice.value) noticeTimer = setTimeout(() => { notice.value = '' }, 6000)
}

// 保存时要**整份带回**的原始配置 —— POST /api/config 是选择性合并，
// 但只发一个键就等于把「其它字段」交给后端的合并规则（见 LibraryManager 同款做法）。
const cfgRaw = ref(null)

// ── 下载调度与冷却（2026-11-26 需求 m05429）──
//
// 策略值必须与后端 config.NormalizeDownloadStrategy 的常量一致（order/roundrobin/
// random/balance）：存进去的是字符串，认不出的一律按 order 走。
const STRATEGY_OPTIONS = [
  { value: 'order', label: '顺序', desc: '按「取音渠道」里的顺序，每次都从第一条问起。可预期，适合只用一个源。' },
  { value: 'roundrobin', label: '轮询', desc: '每下一首换一个起点，几条渠道轮流当第一。分散压力，避免只耗一家。' },
  { value: 'random', label: '随机', desc: '每首随机打乱渠道顺序。多个源都能用时最不容易被单家限流盯上。' },
  { value: 'balance', label: '负载均衡', desc: '按各源最近的成败自动排：成功多的先问，冷却中的排最后。' },
]
const strategyOptions = STRATEGY_OPTIONS
const strategyValue = ref('order')
// 冷却秒数：0 = 用默认 60；负数 = 关闭（与 config.SourceCooldown 同口径）。
const cooldownSec = ref(60)
const cooldownOn = ref(true)

const strategyLabel = computed(() => (STRATEGY_OPTIONS.find((o) => o.value === strategyValue.value) || STRATEGY_OPTIONS[0]).label)
const schedulerSummary = computed(() => `${strategyLabel.value} · ${cooldownOn.value ? `冷却 ${cooldownSec.value} 秒` : '冷却已关'}`)

async function saveStrategy(v) {
  const prev = strategyValue.value
  if (v === prev) return
  strategyValue.value = v
  // 先就地写进 cfgRaw 再发请求：另一个设置项（比如冷却秒数）如果紧接着保存，
  // 它会把 cfgRaw 整份带上 —— 不同步的话，第二次请求就把刚选的策略覆盖回旧值
  // （2026-11-26 实测：连点「轮询」再改冷却秒数，策略会被打回顺序）。
  cfgRaw.value = { ...(cfgRaw.value || {}), download_strategy: v }
  try {
    const res = await ConfigAPI.save({ ...cfgRaw.value })
    const bad = apiError(res)
    if (bad) {
      strategyValue.value = prev
      return flash(fail('保存下载顺序', new Error(bad)), true)
    }
    cfgRaw.value = res?.data || cfgRaw.value
    flash('下载顺序已更新')
  } catch (e) {
    strategyValue.value = prev
    flash(fail('保存下载顺序', e), true)
  }
}

async function saveCooldown(seconds) {
  // 关闭写 -1，开启写正数（0 会让后端回落成默认 60，那就没法表达「关闭」了）。
  const raw = Number(seconds)
  const value = cooldownOn.value ? (Number.isFinite(raw) && raw >= 15 ? Math.min(1800, Math.round(raw)) : 60) : -1
  const prevSec = cooldownSec.value
  const prevOn = cooldownOn.value
  cooldownSec.value = value > 0 ? value : prevSec
  cooldownOn.value = value > 0
  // 同 saveStrategy：先把新值并进 cfgRaw，避免下一次整份保存把别的设置项写回旧值。
  cfgRaw.value = { ...(cfgRaw.value || {}), source_cooldown_seconds: value }
  try {
    const res = await ConfigAPI.save({ ...cfgRaw.value })
    const bad = apiError(res)
    if (bad) {
      cooldownSec.value = prevSec
      cooldownOn.value = prevOn
      return flash(fail('保存音源冷却', new Error(bad)), true)
    }
    cfgRaw.value = res?.data || cfgRaw.value
    flash(value > 0 ? `音源冷却 ${value} 秒` : '音源冷却已关闭')
  } catch (e) {
    cooldownSec.value = prevSec
    cooldownOn.value = prevOn
    flash(fail('保存音源冷却', e), true)
  }
}

function toggleCooldown() {
  cooldownOn.value = !cooldownOn.value
  saveCooldown(cooldownOn.value ? cooldownSec.value : -1)
}

const qualityOptions = QUALITY_MODE_OPTIONS
const qualityValue = ref('')

const namingOptions = [
  {
    value: 'artist-title',
    label: '歌手 - 歌名',
    sample: '周杰伦 - 晴天.flac',
  },
  {
    value: 'title-artist',
    label: '歌名 - 歌手',
    sample: '晴天 - 周杰伦.flac',
  },
]
const namingValue = ref('artist-title')

const downloadDir = ref('')
/** 目录选择弹窗：{ open, field: 'download'|'cache'|'log', start } */
const dirPicker = ref({ open: false, field: 'download', start: '' })

/**
 * 收下一颗目录（来自宿主选择器，或回退时的自绘目录树）。
 *
 * st 只在宿主路径上有值：它带「这个目录现在能不能读」的结论。不能读时**不拦**，
 * 仍然把路径填进输入框 —— 用户至少能看清自己选了什么，点保存时后端会给出
 * 可操作的错误；完全不填反而像「我点的那一下丢了」。
 */
function applyDir(field, path, st) {
  if (!path) return
  if (field === 'cache') cacheDir.value = path
  else if (field === 'log') logDir.value = path
  else downloadDir.value = path
  if (st && st.path && !st.readable) {
    // 选完但还没生效：宿主侧授权可能是异步落库的。给一句能照着做的话。
    trimPickBad.value = true
    trimPickMsg.value = st.hint || '这个目录还没进入授权范围，稍等几秒后重新点一次「选择」。'
  }
}

function onPickDir(p) {
  applyDir(dirPicker.value.field, p, null)
}

/* ── 统一「选目录」入口（2026-10-31）────────────────────────────────────
   用户口径：「用和点击选择后可以不需要出我自己的目录选择器了，直接用飞牛的文件选择器。」

   所以三个「选择」按钮不再直接打开自绘的 NasDirPicker，改走 services/trimHost.js 的
   chooseDirectory()：
     · 宿主桥接可用 → 直接弹**飞牛的**文件选择器（选完即共享授权给曲率，不用再去
       应用设置加一遍）；
     · 宿主不在（普通浏览器 / 开发机 / 飞牛里 SDK 没握上手）→ 再打开自绘目录树，
       保证「浏览器里也能选目录」这条路不丢；
     · 宿主报错（非管理员等）→ 把宿主原话挂到下面那行提示上，同时给自绘目录树兜底。

   为什么不做成「先猜宿主在不在、再决定点哪个按钮」：探测是异步的（要和父窗口握手），
   拿它当门控就等于给按钮加了一颗定时炸弹 —— 2026-10-31 真机上就是这么「点了没反应」的。
*/
const pickingDir = ref('')

async function chooseDirFor(field) {
  if (pickingDir.value) return
  pickingDir.value = field
  trimPickMsg.value = ''
  trimPickBad.value = false
  try {
    const start = field === 'cache' ? cacheDir.value || downloadDir.value
      : field === 'log' ? logDir.value || downloadDir.value
      : downloadDir.value
    const title = field === 'log' ? '选择日志存储目录'
      : field === 'cache' ? '选择缓存目录' : '选择下载目录（曲库）'
    const res = await chooseDirectory({ title, okText: '用这个目录' })
    if (res.ok) {
      // 走宿主路径：顺手让后端认一下这个路径（授权缓存立刻失效 + 回答能不能读）。
      const st = await refreshAuthStatus(res.path).then(() => lastPick.value).catch(() => null)
      applyDir(field, res.path, st)
      if (!trimPickMsg.value) trimPickMsg.value = `已选中 ${res.path}。点「保存目录」生效。`
      return
    }
    if (res.cancelled) return
    // 回退到自绘目录树：宿主不在，或者宿主拒绝弹（文案留在下面一行，别弹红字打断）。
    if (res.error) {
      trimPickBad.value = true
      trimPickMsg.value = fail('选择目录', res.error, '飞牛选择器没能打开，改用曲率自己的目录树')
    }
    dirPicker.value = { open: true, field, start }
  } finally {
    pickingDir.value = ''
  }
}

/* ── 飞牛官方目录选择器（2026-10-31）──────────────────────────────────
   和上面 NasDirPicker 的分工：那个在**已授权**范围内挑目录，这个直接调宿主的
   文件选择器 —— 能看全部盘位、能新建文件夹，选完由系统把该目录**共享授权**给曲率。
   所以它是「第一次配曲库」的正确入口，NasDirPicker 是「已配好、只换个子目录」的
   轻量入口。
   拿到路径后只填进输入框并提示用户点「保存目录」：静默改配置会让「我明明没点保存」
   变成既成事实，而且下载目录和曲库目录是同一个字段，还是要让用户看一眼再落盘。 */
const trimPickMsg = ref('')
const trimPickBad = ref(false)

/* ── 授权提示条（2026-10-31）────────────────────────────────────────────
   数据来自 services/fnosAuth.js（后端 /api/fnos/auth-status 的归一化结果），
   而不是直接读 FnosAPI.status()：那一份回答的是「飞牛音乐服务是否就绪」，
   「有没有授权目录」是另一件事（见 fnosAuth.js 文件头）。
   显隐只认 shouldPrompt()：不在飞牛环境 / 已授权 → 整条不渲染，不留占位。
*/
const showAuthBar = computed(() => shouldPrompt())
const authBarMsg = ref('')
const grantingDir = ref(false)

/** 提示条上的「授权目录」：直接弹飞牛宿主选择器，选完即视为授权完成。 */
async function grantDirFromBar() {
  if (grantingDir.value) return
  grantingDir.value = true
  authBarMsg.value = ''
  try {
    const res = await chooseDirectory({
      title: '选择要授权给曲率的目录',
      okText: '授权这个目录',
    })
    if (res.cancelled) return
    if (!res.ok) {
      // 自己的按钮点了却没弹出来 —— 这句必须说清「为什么 + 还能怎么办」，
      // 否则用户看到的就是「点了没反应」。
      authBarMsg.value = res.fallback
        ? fail('授权目录', res.error, '飞牛的文件选择器没打开（当前可能不在飞牛桌面里），可以到「应用中心 → 曲率 → 设置 → 授权目录」手动添加')
        : fail('授权目录', res.error, '授权没有完成，请重试')
      return
    }
    // 选完立刻让后端丢掉授权缓存并回答「这个路径现在读得到吗」。
    // 用户口径是「选完直接可用」，所以这里不要求他再去点一次「我已授权，刷新」。
    const st = await refreshAuthStatus(res.path)
    const pick = lastPick.value
    const usable = pick ? pick.readable : !!st?.authorized
    if (usable) {
      authBarMsg.value = ''
      // 曲库目录还是空的就顺手填上 —— 用户刚授权的目录八成就是要用的那个。
      if (!downloadDir.value.trim()) downloadDir.value = res.path
    } else {
      authBarMsg.value = pick?.hint || `已选择 ${res.path}，但系统还没确认授权。稍等几秒后再点一次「授权目录」，或到「应用设置 → 授权目录」里添加。`
    }
  } finally {
    grantingDir.value = false
  }
}

/** 打开飞牛官方的「本应用设置页」（唯一能手动管授权目录的那一页）。 */
async function openAppSettingPage() {
  const r = await openAppSetting()
  authBarMsg.value = r.ok
    ? '设置页已打开：在「授权目录」里添加曲库目录后回来，这里会自动刷新。'
    : `${r.error}。也可以手动到「应用中心 → 曲率 → 设置 → 授权目录」。`
}

const cacheDir = ref('')
const savingDirs = ref(false)
const dirError = ref('')
// 运行日志落盘（2026-10-26 起有「位置」设置；2026-11-01 用户 m00938「必须能追查」
// → 改成默认开、可关、可换目录）。
//
// 三个 ref 各管一件事，别合并：
//   logDiskOn    开关状态（服务端 enabled，默认 true）
//   logDir       用户自定义目录（空串 = 用服务端默认位置，界面上和「没配」是同一件事）
//   logEffective 服务端回的实际写入文件路径 —— 唯一可信的来源，界面上照它显示
const logDiskOn = ref(true)
const logDir = ref('')
const logEffective = ref('')
const savingLogCfg = ref(false)
const logError = ref('')

// ── 下载行为四开关（v2.5.0 从旧 LibraryManager 搬来，逻辑原样）──
// 歌词/封面缺省「开」（后端 pkg/config LyricAutoDownloadOn 同语义：没这个键就是开），
// 收藏自动下载/边听边下缺省「关」（占磁盘和带宽，宁可不自动生效）。
const favAutoDownload = ref(false)
const favAutoBusy = ref(false)
const teeEnabled = ref(false)
const teeBusy = ref(false)
const lyricAutoDownload = ref(true)
const lyricBusy = ref(false)
const coverEmbed = ref(true)
const coverBusy = ref(false)

function asDefaultOn(v) {
  return v === undefined || v === null ? true : !!v
}

// toggleDownloadSwitch 抽出来是因为这四个开关是同一套动作：
// 乐观更新 → 写服务端 → 失败回滚（界面不能骗人）。整份带回其它字段（选择性合并）。
async function toggleDownloadSwitch(onRef, busyRef, key) {
  const next = !onRef.value
  onRef.value = next
  busyRef.value = true
  try {
    const res = await ConfigAPI.save({ ...(cfgRaw.value || {}), [key]: next })
    const bad = apiError(res)
    if (bad) {
      onRef.value = !next
      flash(fail('保存下载行为', new Error(bad)), true)
      return
    }
    cfgRaw.value = res?.data || cfgRaw.value
  } catch (e) {
    onRef.value = !next
    flash(fail('保存下载行为', e), true)
  } finally {
    busyRef.value = false
  }
}

function toggleFavAutoDownload() { return toggleDownloadSwitch(favAutoDownload, favAutoBusy, 'fav_auto_download') }
function toggleTee() { return toggleDownloadSwitch(teeEnabled, teeBusy, 'tee_enabled') }
function toggleLyric() { return toggleDownloadSwitch(lyricAutoDownload, lyricBusy, 'lyric_auto_download') }
function toggleCover() { return toggleDownloadSwitch(coverEmbed, coverBusy, 'cover_embed') }

// ── 后台音质补强（v2.22，见 pkg/intercept/upgrade_sweeper.go）──
//
// 走 /quality/auto-upgrade 而不是 /config：补强除了「设置」还有一截**进程内的活状态**
// （这一轮派了几首、下次什么时候跑、还欠多少首），那部分 config 里没有。
const UPGRADE_INTERVALS = [
  { minutes: 30, label: '30 分钟' },
  { minutes: 60, label: '1 小时' },
  { minutes: 240, label: '4 小时' },
  { minutes: 720, label: '12 小时' },
  { minutes: 1440, label: '1 天' },
]
const UPGRADE_BATCHES = [1, 3, 5, 10]
const QUALITY_LABEL = { highest: '尽量无损（highest）', lossless: '只要无损', '320k': '320k', '192k': '192k', '128k': '128k' }

const upgradeBusy = ref(false)
const upgrade = ref({
  enabled: false, running: false, interval_minutes: 240, batch: 3,
  ignore_cooldown: false, pending: 0, cooling: 0, quality: 'highest', note: '',
  last_run_at: 0, last_dispatched: 0, next_run_at: 0,
})

const upgradeQualityLabel = computed(() => QUALITY_LABEL[upgrade.value.quality] || upgrade.value.quality)
const upgradePendingText = computed(() => {
  const u = upgrade.value
  if (!u.pending && !u.cooling) return '目前没有欠无损的曲目'
  if (u.cooling) return `欠 ${u.pending} 首（${u.cooling} 首在冷却中）`
  return `欠 ${u.pending} 首`
})

/** 读补强状态。失败不挡整页：这块单独静默（它依赖拦截层起来，取音通道没起时本就该没有）。 */
async function loadUpgrade() {
  try {
    const res = await QualityAPI.autoUpgrade.get()
    const d = res?.data
    if (d && typeof d === 'object') upgrade.value = { ...upgrade.value, ...d, note: upgrade.value.note }
  } catch (_) {
    // 静默：设置页的主功能是别的，这块读不到不该弹错
  }
}

function toggleUpgrade() {
  return saveUpgrade({ enabled: !upgrade.value.enabled })
}

/** 保存补强设置：乐观更新 + 失败回滚（与上面几个开关同一套手感）。 */
async function saveUpgrade(patch) {
  const prev = { ...upgrade.value }
  upgrade.value = { ...upgrade.value, ...patch, note: '' }
  upgradeBusy.value = true
  try {
    const res = await QualityAPI.autoUpgrade.save(patch)
    const bad = apiError(res)
    if (bad) {
      upgrade.value = prev
      return flash(fail('保存补强设置', new Error(bad)), true)
    }
    const d = res?.data
    if (d && typeof d === 'object') upgrade.value = { ...upgrade.value, ...d }
    flash('补强设置已更新')
  } catch (e) {
    upgrade.value = prev
    flash(fail('保存补强设置', e), true)
  } finally {
    upgradeBusy.value = false
  }
}

/** 立即/按计划补一轮。now=true 会先清冷却位（「再试一次」）。 */
async function runUpgrade(now) {
  upgradeBusy.value = true
  upgrade.value = { ...upgrade.value, note: '' }
  try {
    const res = await QualityAPI.autoUpgrade.run(now)
    const bad = apiError(res)
    if (bad) return flash(fail('补强', new Error(bad)), true)
    const d = res?.data || {}
    const n = Number(d.dispatched) || 0
    upgrade.value = {
      ...upgrade.value,
      note: n > 0
        ? `已派出 ${n} 首，后台正在取音；结果会出现在「补全整理 → 替换音质」的记录里`
        : '这一轮没有可补的曲目（欠账都已无损、或还在冷却中）',
    }
    await loadUpgrade()
  } catch (e) {
    flash(fail('补强', e), true)
  } finally {
    upgradeBusy.value = false
  }
}

const version = ref('')
const exporting = ref(false)
const exportNote = ref('')
const exportTitle = '打包日志、环境信息与配置（凭据已抹除），可以直接发给别人看'

onMounted(() => {
  load()
  // 与榜单段的页面注入总开关读同一份配置，不在系统页另存副本。
  // 列数偏好是本地的，进页面时已随 prefs 种子化，无需再拉。
  chartInject.load()
  // 主题可能在别的设备上改过（服务端偏好优先），进设置页时同步一次显示。
  themeId.value = loadTheme()
  // 2026-10-31：预探一次宿主桥接，点「浏览盘位选择」时就不用现等握手。
  // 探测结果不影响按钮显隐（以前拿它当显隐条件，飞牛桌面里整块入口都不渲染）。
  detectTrimHost()
  // 授权状态决定「目录」一节里的琥珀提示条要不要出现（见 showAuthBar）。
  // 只查一次、失败静默：查不到只是「不知道」，不该让设置页报错。
  loadAuthStatus()
})

async function load() {
  try {
    const res = await ConfigAPI.get()
    const cfg = res?.data || res?.config
    if (cfg) {
      cfgRaw.value = cfg
      // download_quality_override 是三态：缺省（跟随）就是空串。
      // 旧值（lossless/mp3_320）读到的瞬间归一到新三选一（normalizeQualityMode
      // 与后端 NormalizeQualityMode 同口径），存的时候自然就写回新值。
      qualityValue.value = normalizeQualityMode(cfg.download_quality_override)
      // 下载调度与冷却：0/缺省 = 默认 60 秒且开启；负数 = 关闭（与后端
      // config.SourceCooldown 同一口径，别在这里自创一套三态）。
      strategyValue.value = cfg.download_strategy || 'order'
      const cdSec = Number(cfg.source_cooldown_seconds || 0)
      cooldownOn.value = cdSec >= 0
      cooldownSec.value = cdSec > 0 ? cdSec : 60
      namingValue.value = cfg.filename_format || 'artist-title'
      downloadDir.value = cfg.download_dir || ''
      // 空串 = 默认位置，与「没配」在界面上是同一件事
      cacheDir.value = cfg.cache_dir || ''
      // 日志落盘（2026-11-01）：目录空串 = 用默认位置（与「没配」同一件事）；
      // 开关与「实际写到哪」走下面的 loadLogCfg，那边读的是服务端算出来的生效值。
      logDir.value = cfg.log_dir || ''
      // 下载行为四开关：歌词/封面缺省开，另两个缺省关
      favAutoDownload.value = !!cfg.fav_auto_download
      teeEnabled.value = !!cfg.tee_enabled
      lyricAutoDownload.value = asDefaultOn(cfg.lyric_auto_download)
      coverEmbed.value = asDefaultOn(cfg.cover_embed)
      // 取音渠道：没配/空数组都按后端默认显示（client.js DEFAULT_AUTO_DOWNLOAD_CHANNELS 同口径）
      channels.value = Array.isArray(cfg.auto_download_channels) && cfg.auto_download_channels.length
        ? [...cfg.auto_download_channels]
        : [...DEFAULT_AUTO_DOWNLOAD_CHANNELS]
      // 洛雪脚本自动挑选：缺省开（nil = 开，与后端 LxScriptsAutoOn 同口径）
      lxAuto.value = cfg.lx_scripts_auto !== false
      lxLimit.value = Number(cfg.lx_scripts_limit) > 0 ? Number(cfg.lx_scripts_limit) : 8
    }
  } catch (e) {
    flash(fail('读取设置', e), true)
  }
  // 补强那块单独读（见 loadUpgrade）：它走 /quality/auto-upgrade，
  // 取音通道没起来时读不到是**正常**的，不该把整页设置拖成报错。
  await loadUpgrade()
  try {
    // 洛雪音源列表：只要「启用中的」与它们的顺序（active_source_ids 就是轮询顺序）
    const res = await SourcesAPI.list()
    const data = res?.data || res || {}
    const list = Array.isArray(data.sources) ? data.sources : []
    const ids = Array.isArray(data.active_source_ids) ? data.active_source_ids : []
    const byId = new Map(list.map((x) => [x.id, x]))
    // 按名字去重：两个源同名会落成同一个脚本文件（真机上就有两个都叫
    // 「全豆要[聚合音源]」），实际只轮询一份 —— 数出来 6 个会是假的多。
    const seen = new Set()
    const names = []
    for (const id of ids) {
      const src = byId.get(id)
      if (!src || typeof src.name !== 'string') continue
      const name = src.name.trim()
      if (!name || seen.has(name)) continue
      seen.add(name)
      names.push(shortLxName(name))
    }
    lxScripts.value = names
  } catch (_) {
    // 音源列表读不到不该挡住整页设置：显示「未选择」比整页报错有用
    lxScripts.value = []
  }
  try {
    // 脚本成功率（只读）：读不到就当没样本，tooltip 里会说明，不影响设置页
    const res = await SourcesAPI.lxScripts()
    const data = res?.data || res || {}
    lxRates.value = Array.isArray(data.items) ? data.items : []
  } catch (_) {
    lxRates.value = []
  }
  try {
    const res = await AppAPI.getVersion()
    version.value = res?.data?.version || ''
  } catch (_) {
    // 版本号读不到不该挡住整页设置
  }
  // 日志落盘状态单独读一次：enabled / log_file 只有 /logs/config 有，
  // 配置接口里的 log_dir 只是用户自定义值，不足以判断「到底写不写、写到哪」。
  await loadLogCfg()
}

// 读日志落盘状态（enabled / 实际目录 / 实际文件）。
// 失败静默按「开着」的默认态显示 —— 读不到只是「不知道」，不该让设置页报错。
async function loadLogCfg() {
  try {
    const res = await LogsAPI.config()
    const d = res?.data || res
    if (d && typeof d === 'object') {
      if (typeof d.enabled === 'boolean') logDiskOn.value = d.enabled
      logEffective.value = d.log_file || ''
      if (typeof d.log_dir === 'string') logDir.value = d.log_dir
    }
  } catch (_) { /* 同上：静默 */ }
}

async function saveQuality(v) {
  const prev = qualityValue.value
  qualityValue.value = normalizeQualityMode(v)
  try {
    const res = await ConfigAPI.save({ ...(cfgRaw.value || {}), download_quality_override: qualityValue.value })
    const bad = apiError(res)
    if (bad) {
      qualityValue.value = prev
      return flash(fail('保存下载音质', new Error(bad)), true)
    }
    cfgRaw.value = res?.data || cfgRaw.value
    // 让下载队列立刻按新档位走（不用等下次刷新）
    try {
      const { downloadManager } = await import('../services/downloadManager')
      downloadManager.setQualityMode(qualityValue.value)
    } catch (_) {}
    flash('下载音质已更新')
  } catch (e) {
    qualityValue.value = prev
    flash(fail('保存下载音质', e), true)
  }
}

// ── 取音渠道（需求 m02588）──
//
// `channels` 是**有序数组**，顺序=收藏自动下载的取音优先级（与后端
// pkg/config/channels.go 同一口径）。勾选/排序都**立刻保存**（交互对齐 saveQuality）。
// 关键约束：空数组后端会回落默认 lx→dl→native，用户「以为留了一条」是错觉 ——
// 所以剩最后一条被取消时拦住并说明，而不是发一个空数组出去。
// shortLxName 把脚本名压成一个能塞进标签里的简称。
//
// 用户导入的脚本名五花八门（`全豆要_聚合音源_.js` / `念心音源.js` / `长青SVIP音源.js`），
// 原样显示又长又闹；但**不能乱改**——它得和用户在音源页看到的名字对得上。
// 所以只做「去 .js / 去尾部括注 / 去音源这类通用后缀 / 去首尾分隔符」。
function shortLxName(name) {
  let s = String(name || '').replace(/\.js$/i, '').trim()
  s = s.replace(/[（(][^（()）]*[）)]$/, '').trim()
  s = s.replace(/[_·\-\s]*(音源脚本|音乐源|音源)[_·\-\s]*$/,'').trim()
  s = s.replace(/^[_·\-\s]+|[_·\-\s]+$/g, '')
  return s || String(name || '').replace(/\.js$/i, '')
}

const CHANNEL_META = {
  lx: { short: '洛雪', name: '洛雪音源脚本', desc: '第三方聚合，常是唯一能真给无损的一条' },
  dl: { short: 'musicdl', name: 'musicdl 外挂池', desc: '咪咕/千千/B站等，配置里勾的那几家' },
  native: { short: '原生', name: '曲目原生解析', desc: '曲目自己平台的原生解析（网易云/QQ 等；免登录对收费曲目会静默降档）' },
}
const channels = ref([...DEFAULT_AUTO_DOWNLOAD_CHANNELS])
// 当前选中的洛雪音源脚本（简称，按用户排的轮询顺序）。
//
// 为什么设置页要自己读一次：这是**另一个维度**的选择 —— `channels` 决定「先问哪条渠道」，
// 而这里决定「洛雪这条渠道内部问哪几个脚本、按什么顺序」。用户改完音源页的勾选，
// 回到这里应当立刻看到「轮询」，而不是等重启（后端每次取链都现取名单，同一个口径）。
const lxScripts = ref([])
// 洛雪脚本「按成功率自动挑前 N 个」的状态（2026-12-01 用户要求）。
//
// 后端每次取链都现读配置与记账表（见 pkg/intercept/lxscriptstats.go），
// 这里只负责把「当前会怎么挑」说清楚 —— 不然用户勾了 12 个只看到「轮询 12 个」，
// 而实际只问了 8 个，就成了看不懂的现象。
const lxAuto = ref(true)
const lxLimit = ref(8)
const lxRates = ref([])
const lxSourceLabel = computed(() => {
  const n = lxScripts.value.length
  if (n === 0) return '未选择'
  if (lxAuto.value && n > lxLimit.value) return `自动 · 前 ${lxLimit.value} 个`
  if (n === 1) return lxScripts.value[1 - 1]
  return `轮询 ${n} 个`
})
// 实测成功率最高的一两个脚本：让「自动挑」这件事有据可看。
const lxRateText = computed(() => {
  if (!lxAuto.value) return ''
  const top = lxRates.value
    .filter((r) => Number(r?.asked) > 0)
    .slice(0, 3)
    .map((r) => `${shortLxName(String(r.script || ''))} ${r.rate}%`)
  if (!top.length) return '还没攒够样本（新脚本从 50% 起算）'
  return `实测成功率：${top.join(' · ')}`
})
const lxSourceTitle = computed(() => {
  if (!lxScripts.value.length) return '还没选洛雪音源：先去「音源」页勾选'
  const base = `洛雪按这个顺序挨个问、取实际档位最高的一条：${lxScripts.value.join(' → ')}`
  if (!lxAuto.value) return base
  if (lxScripts.value.length <= lxLimit.value) return `${base}\n（自动挑选已开，但勾选数没超过上限，全部都会问）\n${lxRateText.value}`
  return `${base}\n勾了 ${lxScripts.value.length} 个，超过上限 ${lxLimit.value} 个：按成功率自动挑前 ${lxLimit.value} 个问（名单外还有没试过的脚本时会留一个探索位）\n${lxRateText.value}`
})
const channelsSummary = computed(() =>
  channels.value.map((id) => {
    const short = CHANNEL_META[id]?.short || id
    // 洛雪那条把「内部怎么走」也带上：用户一眼能看到是轮询还是只问一个。
    return id === 'lx' ? `${short}·${lxSourceLabel.value}` : short
  }).join(' → '))
// 行列表 = 已勾选的按优先级在前，未勾选的按默认顺序排在后面（灰显、不可排序）
const channelRows = computed(() => {
  const meta = (id) => CHANNEL_META[id] || { short: id, name: id, desc: '' }
  const rows = channels.value.map((id, i) => ({ id, ...meta(id), checked: true, rank: i + 1 }))
  for (const id of DEFAULT_AUTO_DOWNLOAD_CHANNELS) {
    if (!channels.value.includes(id)) rows.push({ id, ...meta(id), checked: false, rank: 0 })
  }
  return rows
})

function toggleChannel(id) {
  const cur = channels.value
  if (cur.includes(id)) {
    if (cur.length === 1) {
      // 不发送空数组：清空=回落默认，得让用户知道
      return flash('至少留一条，否则回到默认 lx→dl→native', true)
    }
    return saveChannels(cur.filter((x) => x !== id))
  }
  saveChannels([...cur, id]) // 新勾选的排最后（优先级最低，别悄悄抢首位）
}

function moveChannel(id, dir) {
  const cur = channels.value
  const i = cur.indexOf(id)
  const j = i + dir
  if (i < 0 || j < 0 || j >= cur.length) return
  const next = [...cur]
  next.splice(i, 1)
  next.splice(j, 0, id)
  saveChannels(next)
}

async function saveChannels(next) {
  const prev = channels.value
  channels.value = next // 乐观更新：顺序/勾选先落在界面上，失败再回滚
  try {
    const res = await ChartInjectAPI.saveAutoDownloadChannels(next)
    const bad = apiError(res)
    if (bad) {
      channels.value = prev
      return flash(fail('保存取音渠道', new Error(bad)), true)
    }
    cfgRaw.value = res?.data || cfgRaw.value
    flash('取音渠道已更新')
  } catch (e) {
    channels.value = prev
    flash(fail('保存取音渠道', e), true)
  }
}

async function saveNaming(v) {
  const prev = namingValue.value
  namingValue.value = v
  try {
    const res = await ConfigAPI.save({ ...(cfgRaw.value || {}), filename_format: v })
    const bad = apiError(res)
    if (bad) {
      namingValue.value = prev
      return flash(fail('保存命名格式', new Error(bad)), true)
    }
    cfgRaw.value = res?.data || cfgRaw.value
    flash('命名格式已更新，只影响之后新下载的文件')
  } catch (e) {
    namingValue.value = prev
    flash(fail('保存命名格式', e), true)
  }
}

async function saveDirs() {
  savingDirs.value = true
  dirError.value = ''
  try {
    const res = await DownloadAPI.saveDirs({ download_dir: downloadDir.value, cache_dir: cacheDir.value })
    const bad = apiError(res)
    if (bad) {
      dirError.value = bad
      return
    }
    const d = res?.data || {}
    if (d.download_dir) downloadDir.value = d.download_dir
    cacheDir.value = d.cache_dir || ''
    dirError.value = ''
    // 操作日志：设置变更也留痕（2026-10-26 用户口径）——改了什么、改成了什么都写清楚。
    logInfo('设置', `保存目录：下载 → ${d.download_dir || '（未改）'} · 缓存 → ${d.cache_dir || '默认位置'}`)
    flash('目录已保存')
  } catch (e) {
    dirError.value = fail('保存存储目录', e)
  } finally {
    savingDirs.value = false
  }
}

// 保存日志目录（2026-11-01 改：只改目录，不动开关）。
// 空串 = 回到默认位置（应用数据目录下的 logs），不是「关闭落盘」了 ——
// 关闭是上面那个开关的事，两件事分两个动作，别让「清空输入框」顺手把日志关了。
async function saveLogDir() {
  savingLogCfg.value = true
  logError.value = ''
  try {
    const res = await LogsAPI.saveConfig({ logDir: logDir.value })
    const bad = apiError(res)
    if (bad) {
      logError.value = bad
      return
    }
    applyLogCfg(res)
    // 操作日志：设置变更也留痕 —— 写清落到哪，出问题时能对上时间点。
    logInfo('设置', `日志目录 → ${logEffective.value || '默认位置'}`)
    flash(logDir.value ? `日志目录已保存：${logEffective.value || logDir.value}` : '日志目录已恢复默认位置')
  } catch (e) {
    logError.value = fail('保存日志目录', e)
  } finally {
    savingLogCfg.value = false
  }
}

// 开 / 关落盘。乐观更新：先翻 UI，失败再翻回来并报错。
// 关掉时明确告诉用户后果（日志退回只留内存、重启即清空），别让人以为还在记。
async function toggleLogDisk() {
  const next = !logDiskOn.value
  const prev = logDiskOn.value
  logDiskOn.value = next
  savingLogCfg.value = true
  logError.value = ''
  try {
    const res = await LogsAPI.saveConfig({ enabled: next })
    const bad = apiError(res)
    if (bad) {
      logDiskOn.value = prev
      logError.value = bad
      return
    }
    applyLogCfg(res)
    logInfo('设置', next ? `运行日志落盘已开启 → ${logEffective.value || ''}` : '运行日志落盘已关闭（只留内存，重启即清空）')
    flash(next ? '已开启日志落盘' : '已关闭日志落盘')
  } catch (e) {
    logDiskOn.value = prev
    logError.value = fail('切换日志落盘', e)
  } finally {
    savingLogCfg.value = false
  }
}

// 把服务端返回值同步到界面。以服务端为准（它会算出生效目录与真实文件路径），
// 前端不自己拼路径 —— 拼错了用户照着去找，找不到更糟。
function applyLogCfg(res) {
  if (!res || typeof res !== 'object') return
  if (typeof res.enabled === 'boolean') logDiskOn.value = res.enabled
  logEffective.value = res.log_file || ''
  if (typeof res.log_dir === 'string') logDir.value = res.log_dir
}

async function exportLogs() {
  exporting.value = true
  exportNote.value = ''
  try {
    const blob = await LogsAPI.exportZip()
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `qulv-logs-${fmtStamp()}.zip`
    document.body.appendChild(a)
    a.click()
    a.remove()
    // 立刻回收：留着的话这个 blob 会一直占内存到刷新
    setTimeout(() => URL.revokeObjectURL(url), 10000)
    exportNote.value = '已下载。里面的配置凭据字段已抹除，可以放心发出去。'
  } catch (e) {
    exportNote.value = ''
    flash(fail('导出运行日志', e), true)
  } finally {
    exporting.value = false
  }
}

function fmtStamp() {
  const d = new Date()
  const p = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}${p(d.getMonth() + 1)}${p(d.getDate())}-${p(d.getHours())}${p(d.getMinutes())}${p(d.getSeconds())}`
}
</script>

<style scoped>
/* 渠道行「上移/下移」的换位过渡：transform 一次，走全局 --ys-ease/--ys-dur-2；
   列表恒为三条（只有换位没有增删），所以只需要 move 过渡，无 enter/leave。 */
.chan-move {
  transition: transform var(--ys-dur-2) var(--ys-ease);
}
</style>
