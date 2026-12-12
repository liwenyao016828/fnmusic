<template>
  <div class="h-full flex flex-col overflow-hidden select-none bg-[var(--ys-canvas)]">
    <!-- ── 顶部搜索与导航条 ──
         页面名「发现音乐」已搬到 App.vue 顶部那一条栏（2026-10-18 用户口径：「把发现了、
         本地曲库等页面名，移到 logo 和音源管理那行去」），这里只在**搜索结果态**出现
         「返回发现」+ 平台筛选 —— 发现态下整条不渲染，hero 直接从顶部开始。 -->
    <div v-if="currentMode === 'search'" class="px-5 sm:px-8 pt-4 sm:pt-5 pb-3 bg-white border-b border-[var(--ys-border)] shrink-0">
      <div class="max-w-[1500px] mx-auto space-y-2.5">

        <!-- 搜索结果态：给一个回发现页的入口 —— 原来这个「清空并返回」按钮挂在搜索框上，
             2026-09-28 搜索框搬去底部播放栏后，得在这里留一个，否则进了结果页回不去。 -->
        <button
          @click="resetToDiscover"
          class="rounded-lg border border-[var(--ys-border)] bg-white px-3 py-1.5 text-xs font-semibold text-gray-600 transition-all hover:border-emerald-200 hover:text-emerald-600"
        >← 返回发现</button>

        <div class="flex items-center gap-1.5 overflow-x-auto pb-0.5">
          <button
            v-for="p in platformsWithMusicDL" :key="p.id"
            @click="switchPlatform(p.id)"
            :class="[
              'px-2.5 sm:px-3 py-1 rounded-lg text-xs font-medium transition-all whitespace-nowrap flex items-center gap-1',
              selectedPlatform === p.id ? 'bg-emerald-600 text-white shadow-sm' : 'bg-[var(--ys-surface-control)] text-gray-500 hover:bg-[var(--ys-surface-hover)]'
            ]"
          >
            <span>{{ p.icon }}</span><span>{{ p.name }}</span>
          </button>
        </div>
      </div>
    </div>

    <!-- ── 内容展示主区域 ── -->
    <div ref="scrollEl" class="flex-1 overflow-y-auto">

      <!--
        0. 未导入 LX 音源时的提示条（**不遮挡内容**）
        官方协议由后端内置，免脚本即可搜索 / 逛榜单 / 看歌单 / 看歌词；
        只有「取直链」这一步需要 LX 协议。因此这里只提示，不禁用。
      -->
      <div v-if="!hasActiveSource" class="max-w-[1500px] mx-auto px-4 pt-5 pb-0 sm:px-7 sm:pt-6">
        <div class="flex flex-wrap items-center gap-2.5 rounded-xl border border-amber-200 bg-amber-50/70 px-4 py-2.5 text-[11px] leading-relaxed text-amber-900">
          <Radio class="w-3.5 h-3.5 shrink-0 text-amber-600" />
          <span class="min-w-0 flex-1">
            <b class="text-amber-700">浏览器还没有导入音源</b> —— 搜索、榜单、歌单、歌词都能正常用；
            播放需要导入音源，下载由<b>后台队列</b>执行（后台渠道可用即可）。
          </span>
          <button
            @click="emit('navigate', 'sources')"
            class="shrink-0 cursor-pointer rounded-lg bg-emerald-600 px-3 py-1.5 font-semibold text-white transition-all hover:bg-emerald-700"
          >导入音源</button>
        </div>
      </div>

      <!-- 榜单 / 歌单 / 分享链接加载失败：一句原因 + 「查看日志」入口（替代原来的 alert） -->
      <div v-if="loadError" class="max-w-[1500px] mx-auto px-4 pt-5 pb-0 sm:px-7 sm:pt-6">
        <InlineNotice :text="loadError" />
      </div>

      <!-- 订阅结果提示：订阅成功 / 已停止更新 / 失败原因 -->
      <div v-if="subNotice" class="max-w-[1500px] mx-auto px-4 pt-5 pb-0 sm:px-7 sm:pt-6">
        <InlineNotice :text="subNotice" :tone="subNoticeTone" />
      </div>

      <!--
        hero 双列头部（布局参考 fnmusic-flow 的 .hero：grid 1.35fr / .65fr，gap 18px，radius 18px）
        左：渐变欢迎卡（eyebrow 日期 + 问候语 + 快捷入口）
        右：深色「正在播放」卡
        主色用项目 emerald，未照搬 flow 的蓝。
      -->
      <div v-if="currentMode === 'discover' && !isChartsSegment" class="max-w-[1500px] mx-auto px-4 pt-5 pb-0 sm:px-7 sm:pt-6">
        <div class="grid grid-cols-1 gap-[18px] lg:grid-cols-[1.2fr_0.8fr]">

          <!--
            左：欢迎卡。
            2026-10-18 起收纳：问候语 +「双平台推荐」两张卡片（歌单分类筛选已挪到**下面一行
            的独立卡片**——用户口径：「那些标签用一个新的卡片，移出下午好的卡片」）。
            原先长在这里的「平台选择（wy/tx）」搬去了「音源管理 → 官方协议」
            （状态见 services/officialPlatform.js）；「排行榜单 / 精选歌单」两个切换胶囊整个去掉 ——
            榜单有自己的顶层导航段，不必在发现页再放第二个入口。
            说明性文案一律收进 title（悬浮可见），不常驻占位。
          -->
          <div class="flex min-w-0 flex-col rounded-[var(--ys-radius-block)] border border-[var(--ys-border)] bg-white px-4 py-4 sm:px-[26px] sm:py-[22px]">
            <!--
              2026-11-21 用户口径（配参考图）：「请重新优化页面布局，参照图片所示的布局样式」，
              四条硬要求：①卡片高度跟随内容自适应；②右侧播放卡与这张卡等高；
              ③弹窗扫码改成卡片内扫码（未扫码时先占一个空白二维码框，点了才在卡内出码）；
              ④平台品牌色只给 Logo 和按钮，卡身保持中性。
              所以这里回到参考图的两段式：卡头「账号连接 + 刷新」，下面并排两张平台卡，
              每张卡 = 品牌标 + 平台名 / 分隔线 / 状态胶囊 / 二维码位 / 品牌色整宽按钮。
              平台名重新常驻显示 —— 2026-10-18 曾把它收进 title，但参考图里它是主标识，
              而且卡里现在没有别的大字，收起来整张卡就只剩一个图标。
            -->
            <div class="flex items-center justify-between gap-3">
              <h2 class="text-[13px] font-semibold text-[var(--ys-text)]">账号连接</h2>
              <!-- 就地刷新两个平台的账号连接状态（不再是「管理账号 → 跳走」）。 -->
              <button
                type="button"
                @click="refreshAccounts()"
                :disabled="accountsLoading"
                title="重新读取两个平台的连接状态"
                aria-label="刷新连接状态"
                class="inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-1 text-[12px] text-[var(--ys-text-aux)] transition-colors hover:bg-black/[0.04] hover:text-[var(--ys-text)] disabled:opacity-50"
              >
                <RefreshCw class="h-3.5 w-3.5" :class="accountsLoading ? 'animate-spin' : ''" />
                <span>刷新</span>
              </button>
            </div>

            <!-- 2026-11-25 用户口径：「移动端适配一下两个扫码卡片。太大了，改为一行两个卡片。
                 我觉得移动端不需要扫码，比较一个手机怎么扫自己。只需要显示是否连接就可以。」
                 所以手机上固定两列，只留品牌标 + 平台名 + 连接状态；二维码位 / 品牌色登录按钮 /
                 每日推荐 / 歌单在 sm 以下全部收起（等宽两栅格 + grid stretch 让两卡等高）。 -->
            <div class="mt-3.5 grid grid-cols-2 gap-2.5 sm:gap-3">
              <div
                v-for="p in recommendPlatforms" :key="p.id"
                class="flex flex-col rounded-[12px] border border-[var(--ys-border)] bg-[var(--ys-surface-sunken)] px-2.5 py-2.5 sm:px-3.5 sm:py-3.5"
              >
                <!-- 卡头：官方品牌标 + 平台名（品牌色只在这里和下面的按钮上出现） -->
                <div class="flex items-center gap-2 sm:gap-2.5" :title="platformCardTitle(p)">
                  <BrandMark :platform="p.id" class="h-7 w-7 shrink-0 sm:h-9 sm:w-9" />
                  <b class="min-w-0 truncate text-[13px] font-semibold tracking-[-0.01em] text-[var(--ys-text)] sm:text-[16px]"><span class="sm:hidden">{{ p.short || p.name }}</span><span class="hidden sm:inline">{{ p.name }}</span></b>
                  <!--
                    移动端：状态胶囊紧跟在平台名后面同一行，字号小一点
                    （用户 2026-11-25：「未连接便签字小一点放在xx音乐后面同一行，
                    点击的时候，弹出项目用的提示框：电脑上扫码…」）。
                    手机扫不了自己屏上的码，所以未连接时点它只给一句提示。
                  -->
                  <span
                    v-if="p.connected"
                    class="shrink-0 rounded-full bg-emerald-50 px-1.5 py-[1px] text-[10px] font-medium leading-[15px] text-emerald-700 sm:hidden"
                  >已连接</span>
                  <button
                    v-else
                    class="shrink-0 rounded-full bg-black/[0.06] px-1.5 py-[1px] text-[10px] font-medium leading-[15px] text-[var(--ys-text-muted)] active:bg-black/[0.1] sm:hidden"
                    title="请在电脑上扫码登录"
                    @click="hintScanOnDesktop(p)"
                  >未连接</button>
                </div>

                <!-- 分隔线只在桌面出现（用户 2026-11-25：「账号连接（移动端）卡片：取消卡片里的线条。」）
                     手机端两列窄卡里，这条线把 logo 行和状态行割成两截，反而更挤。 -->
                <div class="my-2 hidden border-t border-[var(--ys-border)] sm:block sm:my-3"></div>

                <!-- 移动端（sm 以下）：已登录时把昵称留一行；未连接不再重复写「请在电脑上扫码登录」 -->
                <p v-if="p.connected" class="mt-1 truncate text-[10.5px] leading-[15px] text-[var(--ys-text-aux)] sm:hidden">{{ p.nickname || '已登录' }}</p>

                <template v-if="p.connected">
                  <!-- 账号行：谁登着 + 登出（登出=断开本机凭据，下次要重新扫码）。UID 收进 title。 -->
                  <div class="hidden items-center gap-2.5 sm:flex" :title="`UID ${p.uid || '-'}`">
                    <img
                      v-if="p.avatar"
                      :src="p.avatar"
                      class="h-8 w-8 shrink-0 rounded-full object-cover"
                      referrerpolicy="no-referrer"
                      @error="(e) => (e.target.style.display = 'none')"
                    />
                    <div v-else class="grid h-8 w-8 shrink-0 place-items-center rounded-full bg-[var(--ys-surface-control)] text-[12px] font-bold text-gray-500">
                      {{ (p.nickname || p.name).slice(0, 1) }}
                    </div>
                    <b class="min-w-0 flex-1 truncate text-[13px] font-medium text-[var(--ys-text)]">{{ p.nickname || '已登录' }}</b>
                    <button
                      class="shrink-0 rounded-full border border-[var(--ys-border)] px-2.5 py-1 text-[11.5px] font-medium text-[var(--ys-text-muted)] transition-colors hover:border-rose-300 hover:bg-rose-50 hover:text-rose-600 disabled:opacity-50"
                      :disabled="!!platformBusy"
                      @click="requestDisconnectPlatform(p)"
                    >{{ platformBusy === p.id + ':disconnect' ? '登出中…' : disconnectArmId === p.id ? '确认登出？' : '登出' }}</button>
                    <p v-if="disconnectArmId === p.id" class="text-[10px] text-rose-700" role="status">将断开 {{ p.name }} 凭据，下次需重新扫码登录。5 秒内再点一次确认。</p>
                  </div>

                  <!-- 每日推荐（提示语收进 title） -->
                  <button
                    @click="loadRecommend(p.id, 'daily')"
                    :disabled="!!recommendLoading"
                    :title="p.dailyHint"
                    class="ys-press mt-3 hidden w-full items-center gap-2 rounded-[10px] border border-[var(--ys-border)] bg-white px-2.5 py-2.5 text-left hover:border-emerald-500/30 hover:bg-[var(--ys-accent-soft)] disabled:opacity-60 sm:flex"
                  >
                    <div class="grid h-8 w-8 shrink-0 place-items-center rounded-[8px] bg-[var(--ys-accent-soft)] text-[var(--ys-accent)]">
                      <CalendarHeart class="h-4 w-4" />
                    </div>
                    <b class="min-w-0 flex-1 text-[12.5px] font-medium text-[var(--ys-text)]">每日推荐</b>
                    <Loader2 v-if="recommendLoading === p.id + ':daily'" class="h-4 w-4 shrink-0 animate-spin text-emerald-600" />
                    <ChevronRight v-else class="h-4 w-4 shrink-0 text-[var(--ys-text-aux)]" />
                  </button>

                  <!-- 我的歌单（最多 4 个） -->
                  <div v-if="p.playlists.length" class="mt-2.5 hidden sm:block">
                    <span class="mb-1.5 block text-[11px] text-[var(--ys-text-aux)]">我的歌单</span>
                    <div class="flex flex-wrap gap-1.5">
                      <button
                        v-for="pl in p.playlists.slice(0, 4)" :key="pl.id"
                        @click="loadRecommend(p.id, 'playlist', pl.id)"
                        :disabled="!!recommendLoading"
                        class="max-w-full truncate rounded-full bg-black/[0.04] px-2.5 py-1.5 text-[11px] text-[var(--ys-text-muted)] transition-colors hover:bg-[var(--ys-accent-soft)] hover:text-[var(--ys-accent)] disabled:opacity-60"
                        :title="pl.name + (pl.count ? ` · ${pl.count} 首` : '')"
                      >{{ pl.name }}</button>
                    </div>
                  </div>
                  <p v-else-if="p.playlistsLoading" class="mt-2.5 hidden text-[11px] text-[var(--ys-text-aux)] sm:block">正在读取歌单…</p>
                </template>

                <!-- 未连接：状态胶囊 + 卡内二维码位 + 品牌色整宽按钮（原弹窗已去掉） -->
                <template v-else>
                  <div class="hidden justify-center sm:flex">
                    <span class="rounded-full bg-black/[0.06] px-3 py-1 text-[11.5px] font-medium text-[var(--ys-text-muted)]">未连接</span>
                  </div>

                  <!-- 二维码位：没点登录时是空白占位框（虚线），点了就在原地出码 —— 
                       用户 2026-11-21：「把文字『登录同步歌单』所在的位置替换为一个空白二维码框；
                       点击扫码后，再在卡片内显示二维码」。 -->
                  <div class="mt-3 hidden flex-col items-center sm:flex">
                    <div
                      class="grid h-[132px] w-[132px] place-items-center overflow-hidden rounded-[10px] bg-white"
                      :class="qrFor(p.id) ? 'border border-[var(--ys-border)]' : 'border border-dashed border-[var(--ys-border-strong)]'"
                    >
                      <img
                        v-if="qrFor(p.id)?.image"
                        :src="qrFor(p.id).image"
                        class="h-full w-full object-contain p-1.5"
                        alt="登录二维码"
                      />
                      <span v-else-if="qrFor(p.id)" class="px-2 text-center text-[11px] text-[var(--ys-text-aux)]">{{ QR_TEXT.rendering }}</span>
                      <QrCode v-else class="h-7 w-7 text-[var(--ys-text-aux)] opacity-30" aria-hidden="true" />
                    </div>
                    <!-- 状态行常驻占位（没会话时留空）：两张卡同一行等高，
                         少一行字就会把下面那颗按钮顶错位。 -->
                    <p
                      class="mt-1.5 h-[16px] w-full text-center text-[11.5px] font-medium leading-[16px]"
                      :class="qrFor(p.id)?.ok ? 'text-emerald-600' : qrFor(p.id)?.expired ? 'text-rose-500' : 'text-[var(--ys-text-muted)]'"
                    >{{ qrFor(p.id)?.status || '' }}</p>
                  </div>

                  <!-- 品牌色只给按钮（网易云红 / QQ 绿），卡身保持中性 -->
                  <button
                    @click="onPlatformLoginButton(p)"
                    :disabled="!!platformBusy"
                    :title="p.loginHint"
                    class="ys-press mt-2.5 mb-3 hidden h-10 w-full rounded-[8px] text-[13px] font-semibold text-white transition-[filter] hover:brightness-95 disabled:opacity-50 sm:block"
                    :style="{ backgroundColor: p.brand }"
                  >{{ platformLoginLabel(p) }}</button>
                </template>
              </div>
            </div>

            <!-- 卡片区内的失败提示（一句人话，完整信息进日志） -->
            <div v-if="platformError" class="mt-3">
              <InlineNotice :text="platformError" />
            </div>
          </div>

          <!-- 右：正在播放（深色卡，同 flow 的 .now） -->
          <!-- 深色「正在播放」卡：**移动端隐藏**（用户 2026-09-28：「发现音乐页面可以单独优化移动端：
               可以隐藏黑色卡片播放器」）。桌面端（≥768px）保持原样。 -->
          <!--
            深色卡重做（v2.11.0）：
              · 底色 #172033（藏青）→ #0B0B0C（近黑）：Apple Music 的悬浮播放块是纯中性近黑，
                藏青会让整块偏「游戏风」；配白卡片也更干净。
              · 三个圆圈按钮里的 `‹ ▶ ❚❚ ›` 字符换成 lucide 图标 —— 字符在 macOS 上是
                全角偏细的字形，粗细与描边对不上，是「不像原生控件」的直接原因。
              · 主播放键反转成**白底黑图标**（Apple Music 桌面的做法），整块只有这一个高对比焦点。
          -->
          <!-- v2.33.0：整卡重做为「封面当背景 + iOS 计时器式立体滚动歌词」的极简版：
               只留歌名/歌手 + 滚动歌词，播放控制交给底部灵动播放条，不再重复。 -->
          <DiscoverLyricPlayer
            class="hidden md:block"
            :song="currentSong"
            :greeting="heroGreeting"
            :playing="isPlaying"
            :lyric-data="lyricData"
            :trans-data="transData"
            :current-time="currentTime"
            :duration="duration"
            @seek="emit('seek', $event)"
          />
        </div>
      </div>

      <!--
        歌单分类快捷筛选（**独立卡片，在问候卡下面一行**）。
        2026-10-18 用户口径：「下面的标签，全部，国语这些用一个新的卡片，移出下午好的卡片，
        放在下一行」——原来它挤在渐变问候卡内部右下角，把卡片塞得很满。

        显示条件是「该平台**有**分类」而不是「平台是网易云」——
        各平台能力不同：网易云固定表、QQ 动态拉、酷狗/酷我没有（后端返回空数组）。

        只露**一行**，其余用「+N」收起：分类动辄几十个（QQ 有 65 个），全铺出来会把
        下面的歌单网格挤到很下面。同时按**使用次数**排序，折叠后露出的基本就是常用的那几个；
        当前选中的那个会强制排到第一位，保证「正在筛什么」始终可见。
      -->
      <div
        v-if="currentMode === 'discover' && !isChartsSegment && sortedCategories.length > 0"
        class="max-w-[1500px] mx-auto px-4 pt-3.5 sm:px-7"
      >
        <div class="rounded-[var(--ys-radius-block)] border border-[var(--ys-border)] bg-white px-2.5 py-2 sm:px-3.5 sm:py-2.5">
          <div class="flex items-start gap-1.5">
            <div
              ref="catBoxRef"
              class="relative flex min-w-0 flex-1 flex-wrap items-center gap-1 overflow-hidden"
              :style="catExpanded ? {} : { maxHeight: catBoxMaxH }"
            >
              <button
                v-for="cat in sortedCategories" :key="cat.id"
                @click="selectPlaylistCategory(cat.id)"
                :class="[
                  'px-3 py-1 rounded-full text-[11px] whitespace-nowrap transition-colors',
                  selectedCategory === cat.id
                    ? 'bg-[var(--ys-text)] text-white font-medium'
                    : 'text-[var(--ys-text-muted)] ring-1 ring-[var(--ys-border)] hover:bg-black/[0.04] hover:text-[var(--ys-text)]'
                ]"
              >{{ cat.name }}</button>
            </div>

            <!-- 折叠开关：折叠时显示「+N」，展开后变「收起」 -->
            <button
              v-if="hiddenCatCount > 0 || catExpanded"
              @click="catExpanded = !catExpanded"
              class="shrink-0 rounded-full bg-black/[0.05] px-2.5 py-1 text-[11px] font-medium text-[var(--ys-text-muted)] transition-colors hover:bg-black/[0.08] hover:text-[var(--ys-text)]"
              :title="catExpanded ? '收起分类' : `还有 ${hiddenCatCount} 个分类`"
            >{{ catExpanded ? '收起' : `+${hiddenCatCount}` }}</button>
          </div>
        </div>
      </div>

      <!-- 1. 发现大厅 - 排行榜单网格 (紧凑精致卡片排版) -->
      <!--
        榜单段（导航里那一格）。
        2026-10-18 起它不再是独立页：**导航「榜单」段与发现页「排行榜单」胶囊是同一份 UI** ——
        同一份 toplists、同一个卡片网格、同一个注入开关，只是入口不同。
      -->

      <div v-if="currentMode === 'discover' && isChartsSegment" class="max-w-[1500px] mx-auto px-4 py-4 ys-bottom-clear sm:px-7 sm:py-6">
        <!-- 榜单网格：**只**长在导航「榜单」段里。
             2026-10-18 用户口径：「去掉排行榜单和精选歌单（切换胶囊），发现页默认展示歌单」——
             发现页不再渲染这张网格，删掉 ChartManager.vue 后「榜单管理」收成这里一个折叠面板：
             浏览时收着，要勾选时展开，网格一行都不动。 -->
        <div class="mb-3">
          <button
            type="button"
            @click="showInjectPanel = !showInjectPanel"
            :aria-expanded="showInjectPanel"
            title="勾选后这些榜单会以在线歌单出现在飞牛音乐里；只保留能播放的曲目，所以会比平台榜单短"
            class="flex w-full flex-wrap items-center gap-x-2 gap-y-1.5 rounded-xl border border-[var(--ys-border)] bg-white px-3 py-2.5 text-left transition-colors hover:border-emerald-200 sm:px-3.5"
          >
            <Trophy class="w-4 h-4 shrink-0 text-amber-500" />
            <span class="text-[12px] font-bold text-gray-800 whitespace-nowrap">排行榜单</span>
            <span class="min-w-0 flex-1" />
            <span
              v-if="chartInjectIds.length"
              class="shrink-0 text-[11px] font-bold text-emerald-600 whitespace-nowrap"
            >已勾选 {{ chartInjectIds.length }} 张</span>
            <!-- 面板收着的时候也要能一眼看出注入开没开、有没有在用 -->
            <span
              class="shrink-0 rounded-full px-2 py-0.5 text-[10px] font-bold whitespace-nowrap"
              :class="chartInjectEnabled ? 'bg-emerald-50 text-emerald-600' : 'bg-[var(--ys-surface-sunken)] text-gray-500'"
            >{{ chartInjectEnabled ? '注入已开' : '注入已关' }}</span>
            <ChevronRight
              class="w-3.5 h-3.5 shrink-0 text-gray-500 transition-transform duration-200 motion-reduce:duration-0"
              :class="showInjectPanel ? 'rotate-90' : ''"
            />
          </button>

          <!-- 展开：与旧「榜单管理」页同一批开关，只是不再各占一屏 -->
          <div v-if="showInjectPanel" class="mt-2 space-y-2 rounded-xl border border-[var(--ys-border)] bg-white p-3.5">
            <div class="flex flex-wrap items-center gap-2">
              <button
                type="button"
                :disabled="chartInjectBusy"
                @click="toggleChartInjectEnabled"
                class="rounded-full px-3 py-1 text-[11px] font-bold transition-colors disabled:opacity-40"
                :class="chartInjectEnabled ? 'bg-emerald-600 text-white' : 'bg-[var(--ys-surface-sunken)] text-gray-500'"
              >{{ chartInjectEnabled ? '已启用' : '已停用' }}</button>
              <button
                type="button" :disabled="chartInjectBusy" @click="selectAllLoaded"
                class="rounded-full border border-[var(--ys-border)] px-3 py-1 text-[11px] font-bold text-gray-600 transition-colors hover:border-emerald-200 hover:text-emerald-600 disabled:opacity-40"
              >全部启用</button>
              <button
                type="button" :disabled="chartInjectBusy" @click="clearChartInjects"
                class="rounded-full border border-[var(--ys-border)] px-3 py-1 text-[11px] font-bold text-gray-600 transition-colors hover:border-rose-300 hover:text-rose-500 disabled:opacity-40"
              >全部关闭</button>
              <button
                type="button" :disabled="chartInjectBusy" @click="selectOnlyChartPlatform('wy')"
                class="rounded-full border border-[var(--ys-border)] px-3 py-1 text-[11px] font-bold text-gray-600 transition-colors hover:border-emerald-200 hover:text-emerald-600 disabled:opacity-40"
              >仅网易云</button>
              <button
                type="button" :disabled="chartInjectBusy" @click="selectOnlyChartPlatform('tx')"
                class="rounded-full border border-[var(--ys-border)] px-3 py-1 text-[11px] font-bold text-gray-600 transition-colors hover:border-emerald-200 hover:text-emerald-600 disabled:opacity-40"
              >仅 QQ 音乐</button>
              <span class="text-[10px] text-gray-300">{{ chartInjectBusy ? '保存中…' : injectSavedText }}</span>
            </div>

            <!-- 页面注入开关：注的是**飞牛自带页面**（首页/歌单页那几个卡），与上面「榜单进歌单」是两件事。
                 解释文字收进 title，不再常驻两行小字。 -->
            <label
              class="flex cursor-pointer items-start gap-2 rounded-lg bg-[var(--ys-surface-sunken)] px-3 py-2"
              title="关掉就逐字节原样返回官方页面 —— 页面显示不对时这是退路；改动在飞牛页面下次加载时生效"
            >
              <input type="checkbox" :checked="uiInjectEnabled" :disabled="chartInjectBusy" @change="toggleUIInject" class="mt-0.5 shrink-0" />
              <span class="min-w-0 text-[11px] leading-snug text-gray-600">
                <strong class="text-gray-700">在飞牛音乐显示 AI 面板</strong>
              </span>
            </label>

            <!-- 显示首数（用户 2026-10-24：榜单首数可设）。
                 这里只设**全局**的；单个榜要在卡片上单独调（见卡片右上角的下拉）。
                 后端 0 = 跟随内置默认（100），所以「默认」这一档发的是 clear。 -->
            <div class="flex flex-wrap items-center gap-2 rounded-lg bg-[var(--ys-surface-sunken)] px-3 py-2"
                 title="每个注入的榜单在飞牛音乐里显示多少首；单个榜单可以在卡片上单独改">
              <span class="text-[11px] font-bold text-gray-700 whitespace-nowrap">显示首数</span>
              <SelectField
                class="w-36"
                :model-value="chartSizeModelValue"
                :options="CHART_SIZE_OPTIONS"
                @update:model-value="onPickGlobalChartSize"
              />
              <span class="text-[10px] text-gray-500">{{ chartSizeHint }}</span>
            </div>

            <!-- 音质：勾选的榜单在飞牛里点播放/下载时用哪一档（后端拦截层读它） -->
            <div class="flex flex-wrap items-center gap-2 rounded-lg bg-[var(--ys-surface-sunken)] px-3 py-2" :title="autoDownloadQualityHint">
              <span class="text-[11px] font-bold text-gray-700 whitespace-nowrap">音质下载</span>
              <SelectField
                class="w-36"
                :model-value="chartInjectState.autoDownloadQuality.value"
                :options="AUTO_DOWNLOAD_QUALITY_OPTIONS"
                @update:model-value="setAutoDownloadQuality"
              />
            </div>

            <p v-if="chartInjectError" class="text-[11px] text-rose-500">{{ chartInjectError }}</p>
          </div>
        </div>
        <div v-if="isLoadingCharts" class="flex flex-col items-center justify-center py-20 text-gray-500">
          <Loader2 class="w-8 h-8 animate-spin text-emerald-600 mb-2" />
          <p class="text-xs">正在载入权威榜单...</p>
        </div>
        <div v-else class="grid gap-3" :class="chartGridClass">
          <div
            v-for="chart in visibleToplists" :key="chart.id"
            @click="openChartDetail(chart)"
            class="relative bg-white rounded-xl border border-[var(--ys-border)] p-2.5 hover:border-emerald-200 hover:shadow-sm transition-all cursor-pointer flex items-center gap-3 group"
          >
            <!--
              注入开关（右上角）。`@click.stop` —— 卡片整块是「看榜单详情」，
              点这里只切注入，不能顺手把详情也打开。
              触摸屏没有 hover，所以未勾选时也保持半透明可见（不然手机上找不到）。
            -->
            <button
              type="button"
              :disabled="chartInjectBusy"
              :title="isChartInjected(chart) ? '从飞牛音乐的歌单里移除' : '加入飞牛音乐的歌单列表'"
              @click.stop="toggleChartInject(chart)"
              class="absolute right-2 top-2 z-10 rounded-full px-2 py-0.5 text-[10px] font-bold transition-all disabled:opacity-40 whitespace-nowrap"
              :class="isChartInjected(chart)
                ? 'bg-emerald-600 text-white shadow-sm'
                : 'bg-[var(--ys-surface-sunken)] text-gray-500 opacity-60 group-hover:opacity-100 group-hover:bg-emerald-50 group-hover:text-emerald-600'"
            >{{ isChartInjected(chart) ? '★ 已注入' : '+ 注入' }}</button>
            <!-- 已注入的榜：右下角标出「这个榜显示几首」，点一下改成别的数（只改这一个榜）。
                 未注入时不显示 —— 那是配置噪音。 -->
            <button
              v-if="isChartInjected(chart)"
              type="button"
              :disabled="chartInjectBusy"
              title="点一下改这个榜显示多少首（只影响这一个榜）"
              @click.stop="cycleChartSize(chart)"
              class="absolute bottom-2 right-2 z-10 rounded-full bg-[var(--ys-surface-sunken)] px-2 py-0.5 text-[10px] font-bold text-gray-500 transition-colors hover:bg-emerald-50 hover:text-emerald-600 disabled:opacity-40 whitespace-nowrap"
            >{{ chartSizeOf(chart) }} 首</button>
            <!-- 固定 76x76px 尺寸封面，杜绝撑大 -->
            <div
              class="relative rounded-lg overflow-hidden bg-[var(--ys-surface-sunken)] shrink-0"
              style="width: 76px; height: 76px; min-width: 76px; min-height: 76px; max-width: 76px; max-height: 76px;"
            >
              <img :src="chart.cover" alt="cover" referrerpolicy="no-referrer" class="w-full h-full object-cover group-hover:scale-105 transition-transform duration-300" />
              <div class="absolute inset-0 bg-black/20 opacity-0 group-hover:opacity-100 flex items-center justify-center transition-opacity">
                <div class="w-7 h-7 rounded-full bg-emerald-600 text-white flex items-center justify-center shadow-md">
                  <Play class="w-3.5 h-3.5 ml-0.5 fill-current" />
                </div>
              </div>
              <span v-if="chart.update_frequency" class="absolute bottom-1 right-1 text-[8px] px-1 py-0.2 rounded bg-black/60 text-white backdrop-blur">
                {{ chart.update_frequency }}
              </span>
            </div>

            <!-- 右侧歌曲预览（`pr-12` 给右上角的注入按钮留位，别被它压住标题） -->
            <div class="flex-1 min-w-0 pr-12">
              <h4 class="text-xs sm:text-sm font-bold text-gray-800 group-hover:text-emerald-600 transition-colors truncate mb-1">
                {{ chart.name }}
              </h4>
              <div class="space-y-0.5">
                <p v-for="(t, idx) in chart.tracks.slice(0, 3)" :key="idx" class="text-[11px] text-gray-500 truncate leading-tight">
                  <span class="text-gray-500 font-mono text-[10px] mr-1">{{ idx + 1 }}.</span>
                  {{ t }}
                </p>
                <p v-if="!chart.tracks.length" class="text-[10px] text-gray-300 italic">点击查看完整歌曲</p>
              </div>
            </div>
          </div>
        </div>
        <ListPager label="榜单分页" :page="chartPage" :page-size="chartPageSize" :total="toplists.length" @change-page="p => changeDisplayPage('chart', p)" @change-size="n => changeDisplaySize('chart', n)" />
      </div>

      <!-- 2. 发现大厅 - 精选歌单网格（发现段的**默认也是唯一**的内容，不再有榜单/歌单切换） -->
      <div v-else-if="currentMode === 'discover' && !isChartsSegment" class="max-w-[1500px] mx-auto px-4 py-4 ys-bottom-clear sm:px-7 sm:py-6">
        <div v-if="isLoadingPlaylists" class="flex flex-col items-center justify-center py-20 text-gray-500">
          <Loader2 class="w-8 h-8 animate-spin text-emerald-600 mb-2" />
          <p class="text-xs">正在载入精选歌单...</p>
        </div>
        <div v-else class="grid gap-3 sm:gap-3.5" :class="playlistGridClass">
          <div
            v-for="pl in playlists" :key="pl.id"
            @click="openPlaylistDetail(pl)"
            class="bg-white rounded-xl border border-[var(--ys-border)] p-2 hover:border-emerald-200 hover:shadow-sm transition-all cursor-pointer group flex flex-col"
          >
            <div class="relative aspect-square rounded-lg overflow-hidden bg-[var(--ys-surface-sunken)] mb-2">
              <img :src="pl.cover" alt="cover" referrerpolicy="no-referrer" class="w-full h-full object-cover group-hover:scale-105 transition-transform duration-300" />
              <div class="absolute inset-0 bg-black/20 opacity-0 group-hover:opacity-100 flex items-center justify-center transition-opacity">
                <div class="w-8 h-8 rounded-full bg-emerald-600 text-white flex items-center justify-center shadow-lg">
                  <Play class="w-4 h-4 ml-0.5 fill-current" />
                </div>
              </div>
              <span class="absolute top-1.5 right-1.5 text-[9px] px-1.5 py-0.5 rounded-full bg-black/50 text-white backdrop-blur flex items-center gap-0.5">
                🔥 {{ formatPlayCount(pl.play_count) }}
              </span>
            </div>
            <h4 class="text-xs font-semibold text-gray-800 line-clamp-2 leading-snug group-hover:text-emerald-600 transition-colors mb-1">
              {{ pl.title }}
            </h4>
            <p class="text-[10px] text-gray-500 truncate mt-auto">
              {{ pl.track_count ? pl.track_count + ' 首 · ' : '' }}{{ pl.creator }}
            </p>
          </div>
        </div>
        <ListPager :sizes="[12, 24, 48]" label="发现歌单分页" :page="playlistPage" :page-size="playlistPageSize" :total="playlistTotal" :loading="isLoadingPlaylists" @change-page="p => changeDisplayPage('playlist', p)" @change-size="n => changeDisplaySize('playlist', n)" />
      </div>

      <!-- 3. 歌曲列表视图 (搜索结果 / 榜单详情 / 歌单详情 公用) -->
      <div v-else class="flex min-h-0 flex-col" :class="currentMode === 'search' ? 'max-w-[1500px] mx-auto px-4 py-4 ys-bottom-clear sm:px-7 sm:py-6 space-y-3' : 'h-full'">
        <!-- 详情页要参与父 flex 的高度分配：固定 h-full 会在头部卡片较高时按整屏算高，
             把列表挤到只剩几行；flex-1 + min-h-0 才能让列表真正吃掉剩余空间。 -->
        <div :class="currentMode !== 'search' ? 'mx-auto flex min-h-0 w-full max-w-[1500px] flex-1 flex-col gap-3 px-4 py-4 ys-bottom-clear-tight sm:px-7 sm:py-6' : 'space-y-3'">
        <!-- 头部导航与批量操作工具栏 -->
        <div class="bg-white rounded-xl border border-[var(--ys-border)] p-3.5">
          <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 mb-2.5">
            <div class="flex items-center gap-2.5 min-w-0">
              <button
                @click="resetToDiscover"
                class="p-1.5 rounded-lg border border-[var(--ys-border)] text-gray-500 hover:bg-[var(--ys-surface-hover)] transition-colors shrink-0"
                title="返回发现"
              >
                <ArrowLeft class="w-4 h-4" />
              </button>
              <div
                class="rounded-lg overflow-hidden bg-[var(--ys-surface-sunken)] shrink-0 flex items-center justify-center"
                style="width: 44px; height: 44px; min-width: 44px; min-height: 44px;"
              >
                <img v-if="currentDetailMeta?.cover" :src="currentDetailMeta.cover" alt="cover" referrerpolicy="no-referrer" class="w-full h-full object-cover" />
                <span v-else class="text-lg">🎵</span>
              </div>
              <div class="min-w-0">
                <h3 class="text-sm font-bold text-gray-800 flex items-center gap-2 truncate">
                  <span class="truncate">{{ currentDetailMeta?.title || (query ? `搜索：“${query}”` : '歌曲列表') }}</span>
                  <span class="text-xs text-gray-500 font-normal shrink-0">({{ activeSongList.length }} 首)</span>
                </h3>
                <p class="text-xs text-gray-500 truncate max-w-md">
                  {{ currentDetailMeta?.desc || (currentMode === 'search' ? '跨平台聚合搜索结果' : '曲率 播放列表') }}
                </p>
              </div>
            </div>

            <!-- 控制按钮群 -->
            <div class="flex items-center gap-2 flex-wrap shrink-0">
              <!-- 一键播放全部 -->
              <button
                @click="playAllSongs"
                :disabled="!activeSongList.length"
                class="px-3 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white text-xs font-semibold flex items-center gap-1.5 shadow-sm transition-all disabled:opacity-50"
              >
                <Play class="w-3.5 h-3.5 fill-current" />
                <span>播放全部</span>
              </button>

              <!-- 播放模式切换 (顺序、随机、循环) -->
              <button
                @click="cyclePlayMode"
                class="px-2.5 py-1.5 rounded-lg bg-[var(--ys-surface-control)] hover:bg-[var(--ys-surface-hover)] text-gray-700 text-xs font-medium flex items-center gap-1.5 transition-all"
                :title="'当前模式：' + playModeLabel"
              >
                <component :is="playModeIcon" class="w-3.5 h-3.5 text-emerald-600" />
                <span>{{ playModeLabel }}</span>
              </button>

              <!-- 一键批量下载到 NAS -->
              <button
                @click="batchDownloadAll"
                :disabled="!activeSongList.length"
                class="px-3 py-1.5 rounded-lg border transition-all text-xs font-semibold flex items-center gap-1.5 bg-emerald-50 hover:bg-emerald-50 border-emerald-200 text-emerald-600 cursor-pointer"
                title="一键下载当前全部歌曲到 NAS"
              >
                <HardDriveDownload class="w-3.5 h-3.5 shrink-0" />
                <span>一键下载全部 ({{ activeSongList.length }})</span>
              </button>

              <!--
                订阅更新（歌单详情 / 榜单详情）：点开选「要做什么」，再建任务。
                以前是一键两条都建 —— 只想自动下载的用户会平白多出一条飞牛同步任务。
              -->
              <template v-if="currentPlaylistRef">
                <button
                  v-if="!subscription"
                  @click="openSubDialog"
                  :disabled="subscribingSub || !activeSongList.length"
                  class="px-3 py-1.5 rounded-lg border transition-all text-xs font-semibold flex items-center gap-1.5 bg-blue-50 hover:bg-blue-100 border-blue-200 text-blue-700 cursor-pointer disabled:opacity-50"
                  title="订阅这个歌单：以后新增的歌自动下载 / 同步到飞牛音乐歌单（可选）"
                >
                  <BellPlus class="w-3.5 h-3.5 shrink-0" />
                  <span>{{ subscribingSub ? '订阅中…' : '订阅更新' }}</span>
                </button>

                <template v-else>
                  <span
                    class="px-3 py-1.5 rounded-lg border text-xs font-semibold flex items-center gap-1.5"
                    :class="subscription.active
                      ? 'bg-emerald-50 border-emerald-200 text-emerald-600'
                      : 'bg-[var(--ys-surface-sunken)] border-[var(--ys-border)] text-gray-500'"
                    :title="subscription.active ? '正在自动下载新增曲目并同步飞牛歌单' : '已暂停，随时可以恢复'"
                  >
                    <BellPlus class="w-3.5 h-3.5 shrink-0" />
                    <span>{{ subscription.active ? '已订阅' : '已暂停' }}</span>
                  </span>
                  <button
                    @click="toggleCurrentSubscription"
                    :disabled="togglingSub"
                    class="px-3 py-1.5 rounded-lg border border-[var(--ys-border)] hover:bg-[var(--ys-surface-hover)] text-gray-600 text-xs font-semibold flex items-center gap-1.5 transition-all cursor-pointer disabled:opacity-50"
                  >
                    <span>{{ togglingSub ? '处理中…' : (subscription.active ? '停止更新' : '恢复更新') }}</span>
                  </button>
                </template>
              </template>

              <!-- 一键监控：搜索结果/榜单详情下把当前列表变成定时监控 -->
              <button
                v-else
                @click="openMonitorDialog"
                :disabled="!activeSongList.length"
                class="px-3 py-1.5 rounded-lg border transition-all text-xs font-semibold flex items-center gap-1.5 bg-blue-50 hover:bg-blue-100 border-blue-200 text-blue-700 cursor-pointer disabled:opacity-50"
                title="把当前列表建成定时监控：以后该来源有新歌会自动下载"
              >
                <BellPlus class="w-3.5 h-3.5 shrink-0" />
                <span>一键监控</span>
              </button>

              <!-- 设置下载目录 -->
              <button
                @click="downloadManager.openDirModal()"
                class="px-2 py-1.5 rounded-lg border border-[var(--ys-border)] hover:bg-[var(--ys-surface-hover)] text-gray-600 text-xs flex items-center gap-1 transition-all cursor-pointer"
                :title="'当前保存目录：' + downloadManager.currentDownloadDir.value"
              >
                <Folder class="w-3.5 h-3.5 text-amber-500" />
                <span class="max-w-[90px] truncate hidden sm:inline">{{ downloadManager.currentDownloadDir.value }}</span>
                <span class="sm:hidden">设置目录</span>
              </button>
            </div>
          </div>
        </div>

        <!-- 歌曲列表主体 -->
        <div v-if="isLoadingDetail || (isSearching && !activeSongList.length)" class="flex flex-col items-center justify-center py-20 text-gray-500">
          <Loader2 class="w-8 h-8 animate-spin text-emerald-600 mb-2" />
          <p class="text-xs">{{ isSearching ? '正在检索歌曲...' : '正在载入曲目列表...' }}</p>
          <!-- 流式搜索进度：第 1 批到货前后都给一句动态状态（源返回/超时数） -->
          <p v-if="isSearching && searchStatusText" class="text-[11px] text-gray-400 mt-1.5">{{ searchStatusText }}</p>
          <button
            v-if="isSearching && streamState.active"
            @click="stopStreamSearch"
            class="mt-3 px-3 py-1.5 rounded-lg border border-[var(--ys-border)] text-xs text-gray-600 hover:bg-[var(--ys-surface-hover)] transition-all cursor-pointer"
          >停止搜索</button>
        </div>

        <div v-else-if="!activeSongList.length" class="flex flex-col items-center justify-center py-20 text-gray-500 bg-white rounded-xl border border-[var(--ys-border)]">
          <Music2 class="w-10 h-10 text-gray-300 mb-2" />
          <p class="text-sm font-semibold text-gray-600">未找到相关歌曲</p>
          <p class="text-xs text-gray-500 mt-1">请尝试更换关键词或在「音源管理」载入更多音源</p>
        </div>

        <div v-else :ref="currentMode !== 'search' ? 'detailListEl' : undefined" class="bg-white rounded-xl border border-[var(--ys-border)] divide-y divide-[var(--ys-border)] overflow-hidden" :class="currentMode !== 'search' ? 'min-h-[220px] flex-1 overflow-y-auto overscroll-contain' : ''">
          <div
            v-for="(song, idx) in visibleDetailSongs" :key="song.id || idx"
            @click="playSong(song, currentMode === 'search' ? idx : (detailPage - 1) * detailPageSize + idx)"
            class="flex items-center gap-2.5 sm:gap-3 px-3 sm:px-4 py-2.5 hover:bg-emerald-50/40 cursor-pointer transition-colors group"
          >
            <!--
              序号 / 播放小图标
              ⚠️ 桌面是「悬停时把序号换成播放图标」，触屏没有 hover —— 手机上永远是序号，
              看不出这一行能点。所以触屏常显播放图标（序号在手机上本来也没用），桌面行为不变。
            -->
            <span class="w-5 sm:w-6 text-center text-xs text-gray-300 font-mono group-hover:hidden hide-on-touch shrink-0">{{ currentMode === 'search' ? idx + 1 : (detailPage - 1) * detailPageSize + idx + 1 }}</span>
            <div class="w-5 sm:w-6 hidden group-hover:flex show-on-touch-flex items-center justify-center shrink-0">
              <Play class="w-3.5 h-3.5 text-emerald-600 fill-current" />
            </div>

            <!-- 封面缩略图 -->
            <div class="w-9 h-9 rounded-lg overflow-hidden bg-[var(--ys-surface-sunken)] shrink-0 flex items-center justify-center">
              <img v-if="song.cover" :src="song.cover" alt="cover" referrerpolicy="no-referrer" class="w-full h-full object-cover" @error="song.cover = ''" />
              <span v-else class="text-base">🎵</span>
            </div>

            <!-- 歌名与歌手 -->
            <div class="flex-1 min-w-0">
              <p class="text-xs sm:text-sm font-medium text-gray-800 truncate group-hover:text-emerald-600 transition-colors">
                {{ song.name }}
              </p>
              <p class="text-[11px] text-gray-500 truncate">
                {{ song.singer }}{{ song.album ? ' · ' + song.album : '' }}
              </p>
            </div>

            <!-- 渠道标识 -->
            <span class="text-[10px] px-1.5 py-0.5 rounded-full bg-[var(--ys-surface-sunken)] text-gray-500 font-mono shrink-0">
              {{ song.source || 'wy' }}
            </span>

            <!-- 时长 -->
            <span class="text-xs text-gray-500 font-mono shrink-0 w-11 text-right">
              {{ formatDuration(song.interval || song.duration) }}
            </span>

            <!-- 单曲下载到 NAS 按钮 -->
            <div class="shrink-0" @click.stop>
              <!-- 已下载 -->
              <span
                v-if="downloadManager.isSongDownloaded(song)"
                class="px-2 py-0.5 rounded-lg bg-emerald-50 text-emerald-600 text-[11px] font-medium flex items-center gap-1 border border-emerald-200"
                title="已保存至 NAS 存储目录"
              >
                <Check class="w-3.5 h-3.5" />
                <span class="hidden sm:inline">已在NAS</span>
              </span>

              <!-- 下载中 (点击可打开下载任务抽屉) -->
              <span
                v-else-if="downloadManager.isSongDownloading(song)"
                @click="downloadManager.open()"
                class="px-2 py-0.5 rounded-lg bg-emerald-50/60 text-emerald-600 text-[11px] flex items-center gap-1 cursor-pointer hover:bg-emerald-50 transition-colors"
                title="点击查看下载任务进度"
              >
                <Loader2 class="w-3.5 h-3.5 animate-spin text-emerald-600" />
                <span class="hidden sm:inline">下载中</span>
              </span>

              <!-- 未下载，点击下载 (自动加入全局后台队列并滑出下载面板) -->
              <!-- .stop 必须保留：否则会冒泡到整行的 @click=playSong，点下载会顺带开始播放 -->
              <button
                v-else
                @click.stop="downloadSingleSong(song)"
                class="p-1.5 rounded-lg hover:bg-emerald-50 text-gray-500 hover:text-emerald-600 transition-colors cursor-pointer"
                title="下载歌曲到 NAS"
              >
                <Download class="w-4 h-4" />
              </button>
            </div>
          </div>
        </div>
        <div v-if="isSearching && activeSongList.length" class="py-2 text-center text-[11px] text-gray-500">
          {{ searchStatusText || '正在检索歌曲…' }}
          <button v-if="streamState.active" class="ml-2 underline" @click="stopStreamSearch">停止搜索</button>
        </div>
        <ListPager v-if="currentMode !== 'search'" class="ys-detail-pager shrink-0" label="歌单曲目分页" :page="detailPage" :page-size="detailPageSize" :total="activeSongList.length" @change-page="p => changeDisplayPage('detail', p)" @change-size="n => changeDisplaySize('detail', n)" />
        </div>

        <!-- 底部留白由 ys-bottom-clear / ys-bottom-clear-tight（读 `--pb-clear`）统一负责：
             它只压缩列表可用高度，分页始终位于导航与播放条上方，不会像固定 h-full 那样上浮。 -->

        <!-- 触底自动加载的状态行：平时不说话，加载中/没有更多才露一句 -->
        <div
          v-if="currentMode === 'search' && !isSearching && activeSongList.length"
          class="py-3 text-center text-[11px] text-gray-500"
        >
          <span v-if="isLoadingMore">正在加载更多…</span>
          <span v-else-if="streamState.timeouts.length && !isSearching" class="text-gray-400">
            {{ streamState.timeouts.length }} 个源超时未返回（{{ streamState.timeouts.join(' / ') }}）
          </span>
          <span v-else-if="!hasMore && activeSongList.length >= SEARCH_PAGE_SIZE">没有更多了</span>
        </div>
      </div>
    </div>

  </div>

  <!--
    ── 订阅更新弹窗 ──
    勾什么就建什么（下载到本地曲库 / 同步到飞牛歌单），并记住上次选择。
  -->
  <Teleport to="body">
    <div v-if="showSubDialog" class="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/40 backdrop-blur-xs">
      <div class="bg-white rounded-2xl max-w-md w-full p-5 shadow-2xl border border-[var(--ys-border)] max-h-[85vh] overflow-y-auto">
        <div class="flex items-center justify-between mb-3">
          <h3 class="text-sm font-bold text-gray-800">订阅更新</h3>
          <button @click="showSubDialog = false" class="text-gray-500 hover:text-gray-600">
            <X class="w-4 h-4" />
          </button>
        </div>

        <p class="text-[11px] text-gray-500 mb-3 leading-relaxed">
          先记下当前 <b class="text-emerald-600">{{ activeSongList.length }}</b> 首歌作为起点。
          <b class="text-amber-600">第一次只记录、不下载</b>，之后每轮自动下载新增曲目。
        </p>

        <div class="rounded-lg border border-[var(--ys-border)] px-3.5 py-3 mb-3">
          <!-- 2026-11-01：删掉「这个订阅要做什么」标题 —— 下面两个按钮自己说清楚了。 -->
          <div class="space-y-2.5">
            <div class="flex items-start gap-2.5">
              <button
                class="flex shrink-0 items-center gap-1.5 rounded-lg px-3 py-1.5 text-[12px] font-medium transition-all"
                :class="subForm.download ? 'bg-emerald-600 text-white' : 'bg-[var(--ys-surface-control)] text-gray-600 hover:bg-[var(--ys-surface-hover)]'"
                @click="subForm.download = !subForm.download"
              >
                <Check v-if="subForm.download" class="w-3.5 h-3.5" />
                下载到本地曲库
              </button>
              <span class="pt-1.5 text-[11px] leading-relaxed text-gray-500">每轮发现的新歌自动下载到本地</span>
            </div>
            <div class="flex items-start gap-2.5">
              <button
                class="flex shrink-0 items-center gap-1.5 rounded-lg px-3 py-1.5 text-[12px] font-medium transition-all disabled:opacity-40"
                :class="subForm.fnos ? 'bg-emerald-600 text-white' : 'bg-[var(--ys-surface-control)] text-gray-600 hover:bg-[var(--ys-surface-hover)]'"
                :disabled="!subFnosReady"
                @click="subForm.fnos = !subForm.fnos"
              >
                <Check v-if="subForm.fnos" class="w-3.5 h-3.5" />
                同步到飞牛歌单
              </button>
              <span class="pt-1.5 text-[11px] leading-relaxed text-gray-500">
                {{ subFnosReady ? '把曲库里匹配上的曲目写进飞牛音乐歌单' : '飞牛音乐未连接，先到「账号连接」登录' }}
              </span>
            </div>
          </div>
        </div>

        <InlineNotice v-if="subNotice" :text="subNotice" :tone="subNoticeTone" />

        <div class="flex justify-end gap-2 mt-3">
          <button @click="showSubDialog = false" class="px-3 py-1.5 rounded-lg text-xs text-gray-500 hover:bg-[var(--ys-surface-hover)]">取消</button>
          <button
            @click="subscribeCurrent"
            :disabled="subscribingSub || (!subForm.download && !subForm.fnos)"
            class="px-3.5 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white text-xs font-semibold disabled:opacity-50"
          >{{ subscribingSub ? '订阅中…' : '开始订阅' }}</button>
        </div>
      </div>
    </div>
  </Teleport>

  <!-- ── 一键监控弹窗 ── -->
  <Teleport to="body">
    <div v-if="showMonitorDialog" class="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/40 backdrop-blur-xs">      <div class="bg-white rounded-2xl max-w-md w-full p-5 shadow-2xl border border-[var(--ys-border)] max-h-[85vh] overflow-y-auto">
        <div class="flex items-center justify-between mb-3">
          <h3 class="text-sm font-bold text-gray-800">建立定时监控</h3>
          <button @click="showMonitorDialog = false" class="text-gray-500 hover:text-gray-600">
            <X class="w-4 h-4" />
          </button>
        </div>

        <p class="text-[11px] text-gray-500 mb-3 leading-relaxed">
          先记下当前 <b class="text-emerald-600">{{ activeSongList.length }}</b> 首歌作为起点。
          <b class="text-amber-600">第一次只记录、不下载</b>，之后每轮自动下载新增曲目。
        </p>

        <div class="space-y-3">
          <label class="block text-[11px] text-gray-500">
            监控名称
            <input v-model="monitorForm.name" class="mt-1 w-full px-2.5 py-1.5 rounded-lg border border-[var(--ys-line-control)] text-xs" />
          </label>
          <label class="block text-[11px] text-gray-500">
            歌曲来源
            <select v-model="monitorForm.mode" class="mt-1 w-full px-2.5 py-1.5 rounded-lg border border-[var(--ys-line-control)] text-xs">
              <option value="current">当前列表（{{ activeSongList.length }} 首）</option>
              <option value="playlist">绑定歌单链接（需填写）</option>
            </select>
          </label>
          <label v-if="monitorForm.mode === 'playlist'" class="block text-[11px] text-gray-500">
            歌单链接
            <input v-model="monitorForm.link" class="mt-1 w-full px-2.5 py-1.5 rounded-lg border border-[var(--ys-line-control)] text-xs font-mono"
              placeholder="https://music.163.com/playlist?id=..." />
          </label>
          <label class="block text-[11px] text-gray-500">
            检查间隔
            <select v-model.number="monitorForm.interval" class="mt-1 w-full px-2.5 py-1.5 rounded-lg border border-[var(--ys-line-control)] text-xs">
              <option :value="60">每小时</option>
              <option :value="180">每 3 小时</option>
              <option :value="360">每 6 小时</option>
              <option :value="720">每 12 小时</option>
              <option :value="1440">每天</option>
            </select>
          </label>
        </div>

        <InlineNotice
          v-if="monitorMsg"
          :text="monitorMsg"
          :tone="monitorOk ? 'ok' : 'error'"
          class="mt-3"
        />

        <div class="mt-4 flex justify-end gap-2">
          <button @click="showMonitorDialog = false" class="px-3 py-1.5 rounded-lg text-xs text-gray-500 hover:bg-[var(--ys-surface-hover)]">取消</button>
          <button @click="createMonitorFromList" :disabled="creatingMonitor"
            class="px-4 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white text-xs font-semibold disabled:opacity-50">
            {{ creatingMonitor ? '创建中...' : '创建并监控' }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>

  <!-- ── 下载音质选择弹窗（单曲下载前弹出，档位来自官方协议的真实查询） ── -->
  <DownloadQualityModal
    v-model="showQualityModal"
    :song="qualityTargetSong"
    @confirm="onQualityConfirm"
  />
</template>

<script setup>
import { ref, computed, watch, nextTick, onMounted, onUnmounted } from 'vue'
import { markLoaded, isStale } from '../services/viewCache'
// 详情数据（歌单/榜单曲目 + 首屏小请求）的进程内 TTL+LRU 缓存：
// 修复「每次退出再进来都重新拉一遍」，见 services/detailCache.js 顶部说明。
import * as detailCache from '../services/detailCache'
import { SearchAPI, ChartsAPI, MonitorAPI, AccountAPI, PushAPI, ChartInjectAPI, ConfigAPI } from '../api/client'
import { lxRuntime } from '../engine/lx-runtime'
import { qualityLabel, isHighestQuality } from '../engine/quality'
import { downloadManager } from '../services/downloadManager'
import { loadPref, savePref, memGet, memSet, loadBool, onPrefChange } from '../services/prefs'
import { normalizeColumns, listColumnClass, LIST_COLUMNS_KEY } from '../services/listColumns'
import QRCode from 'qrcode'
import DownloadQualityModal from './DownloadQualityModal.vue'
import InlineNotice from './InlineNotice.vue'
import SelectField from './SelectField.vue'
import BrandMark from './BrandMark.vue'
import DiscoverLyricPlayer from './DiscoverLyricPlayer.vue'
import ListPager from './ListPager.vue'
import { displayPage, normalizePageSize, clampPage } from '../services/displayPaging'
import { onNavigate, currentView } from '../services/navBus'
import {
  chartInject,
  chartInjectKey,
  toggleItem as toggleChartItem,
  replaceIds as replaceInjectIds,
  setEnabled as setInjectEnabled,
  setUIInject as setUIInjectEnabled,
  setAutoDownloadQuality,
  setChartSize,
  setChartSizeFor,
  DEFAULT_CHART_SIZE,
  loadConfig as loadInjectConfig,
} from '../services/chartInject'
import { fail, apiError, describeError } from '../services/userMsg'
import { ok as notifyOk, fail as notifyFail, notify } from '../services/feedback'
import { createSearchPager, SEARCH_PAGE_SIZE } from '../services/searchPaging'
import {
  officialPlatform, setOfficialPlatform, ensureOfficialPlatform,
  OFFICIAL_PLATFORM_IDS,
} from '../services/officialPlatform'
import { logError, logInfo, logWarn } from '../services/appLog'
import {
  QR_POLL_MS,
  QR_TEXT,
  LOGIN_SUCCESS_CLOSE_MS,
  qrCheckView,
  qrSessionView,
  shouldCloseAfterLogin,
} from '../services/qrLogin'
import {
  playlistKey, findSubscription, subscribePlaylist, setSubscriptionEnabled, fnosReady,
} from '../services/subscribe'
import {
  Search, Play, Loader2, Music2, Download, HardDriveDownload,
  Folder, ArrowLeft, Shuffle, Repeat, Repeat1, Check, X, Radio, BellPlus,
  CalendarHeart, ChevronRight, Trophy, RefreshCw, QrCode,
  Pause, SkipBack, SkipForward, Disc3,
} from 'lucide-vue-next'

const props = defineProps({
  activeSource: Object,
  // 启用池（有序）。多选激活后：平台按钮取池内并集，取链挑"池里第一个支持该平台的源"。
  activeSourceIds: { type: Array, default: () => [] },
  playMode: {
    type: String,
    default: 'sequence'
  },
  // hero「正在播放」卡用（由 App.vue 传入）
  currentSong: Object,
  lyricData: String,
  transData: String,
  currentTime: Number,
  duration: Number,
  isPlaying: {
    type: Boolean,
    default: false,
  },
  // 底部播放栏的搜索入口（用户 2026-09-28：搜索放播放栏，发现页不再有搜索框）
  barQuery: { type: String, default: '' },
  /** 递增计数：同一个词连搜两次也要能触发 */
  barSearchNonce: { type: Number, default: 0 },
  /**
   * 当前页内分段（`discover` | `charts`）—— 本组件一个人负责两段。
   *
   * 2026-10-18 用户口径：「发现音乐顶部导航榜单与发现排行榜单重复了吧。融合一下，
   * 保留发现排行榜单的内部卡片 ui，替换到导航榜单……逻辑不要重复」。
   * 改法：榜单段直接长成了「排行榜单」那张卡片网格（同一份 toplists、同一个卡片、
   * 同一个注入开关），不再有第二个组件把它再实现一遍；注入设置收进折叠面板。
   */
  segment: { type: String, default: 'discover' },
})

const emit = defineEmits(['play', 'play-all', 'update:play-mode', 'navigate', 'prev', 'next', 'toggle-play', 'seek'])


// ── hero 问候语（参考 flow 的 .eyebrow + hero h1）──
// 2026-11-21：日期 eyebrow 随「账号连接」卡头一起撤掉了（参考图那里只有标题 + 刷新），
// 问候语仍在，只是搬到了右侧播放器卡的闲置态里。
const heroGreeting = computed(() => {
  const h = new Date().getHours()
  if (h < 6) return '夜深了，听点安静的'
  if (h < 12) return '早上好，来点音乐'
  if (h < 14) return '中午好，放松一下'
  if (h < 19) return '下午好，来点音乐'
  return '晚上好，来点音乐'
})

// ── 双平台推荐（网易云 / QQ 音乐的个人推荐）──
const accounts = ref([])                    // 已连接账号（来自 /api/accounts）
const recommendPlaylists = ref({ netease: [], qq: [] })
const recommendPlaylistsLoading = ref(false)
const recommendLoading = ref('')            // 形如 "netease:daily"，用于按按钮转圈

const PLATFORM_META = {
  netease: {
    // mark / markClass 已删（2026-10-18）：卡片头改用 components/BrandMark.vue 的品牌标。
    // 2026-11-21 起平台名重新常驻显示（参考图里它是卡头主标识）。
    id: 'netease', name: '网易云音乐', desc: '独立推荐空间',
    topBorder: 'border-t-[3px] border-t-rose-400',
    source: 'wy', appName: '网易云音乐',
    // 品牌色：只给「扫码登录」按钮用（用户 2026-11-21：「品牌色只用于 Logo 和按钮，
    // 不要给整张卡片染色」）。取客户端图标那颗红，比 #C20C0C 亮一点，白字更清楚。
    brand: '#f2415a',
    loginHint: '扫码登录后可读每日推荐与私人歌单（含创建与收藏）',
  },
  qq: {
    id: 'qq', name: 'QQ 音乐', desc: '独立推荐空间',
    topBorder: 'border-t-[3px] border-t-emerald-400',
    source: 'tx', appName: 'QQ音乐',
    // QQ 音乐的官方绿。
    brand: '#2eb767',
    loginHint: '扫码登录后可读每日推荐与自建 / 收藏歌单',
  },
}

/**
 * 平台卡片头的悬停提示。
 * 卡片头现在只有「品牌标 + 连接状态」（用户 2026-10-18：「去掉 qq 音乐和网易云文字」），
 * 所以平台名与登录说明必须在这儿补齐——信息不丢，版面省一行。
 */
function platformCardTitle(p) {
  if (!p) return ''
  if (p.connected) return `${p.name} · 已连接${p.nickname ? ' ' + p.nickname : ''}`
  return `${p.name} · ${p.loginHint}`
}

const recommendPlatforms = computed(() =>
  ['netease', 'qq'].map((id) => {
    const meta = PLATFORM_META[id]
    const acc = accounts.value.find((a) => a.provider === id)
    const list = recommendPlaylists.value[id] || []
    return {
      ...meta,
      connected: !!acc,
      nickname: acc?.nickname || '',
      avatar: acc?.avatar || '',
      uid: acc?.uid || '',
      dailyHint: acc?.nickname ? `${acc.nickname} 的每日推荐` : '登录后按你的口味生成',
      playlists: list.filter((p) => p.kind === 'playlist'),
      playlistsLoading: recommendPlaylistsLoading.value,
    }
  }),
)

// ── 首屏小请求的 SWR（缓存优先，TTL 内一个请求都不发）──────────────────────────
//
// 为什么需要：`SwipePager` 里切视图 = 组件重建 = `onMounted` 再跑一遍，
// 于是「账号列表 / 我的歌单 / 歌单分类」三个小请求每进一次页面就重发一次。
// 这三样都是几十秒到几小时才变一次的东西，重进重拉纯属白烧。
//
// 与 `memGet/memSet` 的区别：那对是裸 Map（永不过期），适合「拉过就一直用」的字典；
// 这里要「过期后台刷新」，所以走 detailCache（带 TTL + LRU）。

/**
 * 列表类数据（榜单列表 / 精选歌单网格）在会话内的复用期。
 * 这两样原先存 `memGet` 但**永不过期** —— 一旦拉过，整个会话里 `watch(currentView)`
 * 的 SWR 刷新都会被这个短路挡住，永远看不到平台侧的新歌单。
 * 给它一个 5 分钟的复用期：期内一次都不重发，过期后后台刷新、界面照旧不动。
 */
const LIST_TTL = 5 * 60_000

/**
 * 有缓存先上屏 → TTL 内直接返回 → 过期了再用新结果原地替换（不闪骨架屏）。
 *
 * @param {string}   key     缓存 key（空串 = 不缓存）
 * @param {string}   kind    detailCache 的 TTL 类别
 * @param {Function} fetcher () => Promise<value|undefined>；返回 undefined = 没拿到，不写缓存
 * @param {Function} apply   (value) => void，把结果灌进 ref
 * @returns {Promise<void>}
 */
async function swr(key, kind, fetcher, apply) {
  const cached = key ? detailCache.read(key) : undefined
  if (cached && cached.value !== undefined) {
    apply(cached.value)
    if (detailCache.isFresh(key, kind)) return
  }
  const value = await fetcher()
  if (value === undefined) return
  if (key) detailCache.write(key, { value })
  apply(value)
}

async function loadAccounts() {
  try {
    await swr(
      detailCache.cacheKey('accounts', '', 'list'),
      'accounts',
      async () => {
        const res = await AccountAPI.list()
        // code 不对时当作「没拿到」：不要把空账号列表缓存 5 分钟
        return res?.code === 200 ? (res.data?.accounts || []) : undefined
      },
      (list) => { accounts.value = list },
    )
  } catch (_) {
    // 账号列表拉取失败不阻塞发现页
  }
}

async function loadRecommendPlaylists() {
  const key = detailCache.cacheKey('sources', '', 'netease+qq')
  const cached = key ? detailCache.read(key) : undefined
  const apply = (v) => {
    if (!v) return
    if (Array.isArray(v.netease)) recommendPlaylists.value.netease = v.netease
    if (Array.isArray(v.qq)) recommendPlaylists.value.qq = v.qq
  }
  if (cached?.value) apply(cached.value)
  // 缓存命中就别转 loading 圈了 —— 歌单已经在那儿了，再闪一下反而像在重新拉
  recommendPlaylistsLoading.value = !cached?.value
  if (cached?.value && detailCache.isFresh(key, 'sources')) return
  try {
    const [wy, qq] = await Promise.allSettled([
      PushAPI.sources('netease'),
      PushAPI.sources('qq'),
    ])
    const value = {}
    if (wy.status === 'fulfilled' && wy.value?.code === 200) {
      value.netease = wy.value.data?.sources || []
    }
    if (qq.status === 'fulfilled' && qq.value?.code === 200) {
      value.qq = qq.value.data?.sources || []
    }
    // 两个平台都没拿到（比如都没登录）时不写缓存，下次进来还得试
    if (Object.keys(value).length) {
      detailCache.write(key, { value })
      apply(value)
    }
  } finally {
    recommendPlaylistsLoading.value = false
  }
}

/**
 * 账号态变了（登录成功 / 手动「刷新状态」/ 断开账号）→ 先作废账号相关缓存。
 * 不作废的话，账号缓存 5 分钟内会把「刚登录」或「刚登出」盖住，看到的是旧状态。
 */
function invalidateAccountCaches() {
  detailCache.drop(detailCache.cacheKey('accounts', '', 'list'))
  detailCache.drop(detailCache.cacheKey('sources', '', 'netease+qq'))
  detailCache.drop(detailCache.cacheKey('config', '', 'app'))
}

/** 拉取某平台的日推或歌单曲目，灌进歌曲列表直接可播可下 */
async function loadRecommend(provider, kind, id = '') {
  const key = `${provider}:${kind}`
  if (recommendLoading.value) return
  recommendLoading.value = key
  loadError.value = ''
  try {
    const res = await AccountAPI.tracks(provider, kind, id)
    const bad = apiError(res, '读取失败')
    if (bad) {
      loadError.value = bad
      logError('读取账号推荐', bad, `code=${res?.code} message=${res?.message} provider=${provider} kind=${kind}`)
      return
    }
    const songs = res.data?.songs || []
    if (!songs.length) {
      // 空列表多半不是出错，而是登录态过期或该来源本来就没有内容 —— 说清两种可能
      loadError.value = '这个来源没有曲目 —— 可能本来就是空的，也可能是账号登录态已过期，重新登录试试。'
      logWarn('读取账号推荐', '返回 0 首', `${provider}:${kind}`)
      return
    }
    currentMode.value = 'search'
    searchResults.value = songs
    activeSongList.value = songs
    currentDetailMeta.value = {
      title: res.data?.title || `${PLATFORM_META[provider]?.name || provider} · 推荐`,
      desc: `${songs.length} 首 · 来自已连接账号`,
      cover: res.data?.cover || '',
    }
    checkSongsDownloaded(songs)
  } catch (e) {
    loadError.value = fail('读取账号推荐', e)
  } finally {
    recommendLoading.value = ''
  }
}

// ── 平台扫码登录 / 登出（2026-09-27 从「账号连接」搬来：那页的扫码登录与本页重复）──
// 二维码直接长在平台卡里（2026-11-21 去掉弹窗）；状态映射与文案见 services/qrLogin.js。
// 这里只负责「取二维码 → 按 2 秒轮询 → 成功后刷新账号与歌单」这些副作用。
const accountsLoading = ref(false)
const platformBusy = ref('')                // 'netease:qr' / 'netease:disconnect'
const platformError = ref('')               // 卡片区里的一句失败原因
const qr = ref(null)                        // 非空 = 二维码弹窗开着
let qrPollTimer = null
let qrErrLogged = false                     // 每 2 秒一轮，轮询失败只记一次日志，避免刷屏

/** 平台元信息（也带上卡片里那些字段），用于「按 id 找回平台」 */
function platformOf(id) {
  return recommendPlatforms.value.find((p) => p.id === id) || null
}

/**
 * 某个平台当前开着的扫码会话（同一时刻只可能有一个）。
 * 2026-11-21 起二维码直接长在平台卡里，所以模板按平台取 —— 没开就是 null，
 * 那一格显示虚线占位框（用户要求：未扫码时先放一个空白二维码框）。
 */
function qrFor(id) {
  return qr.value && qr.value.platformId === id ? qr.value : null
}

/**
 * 未连接卡上那颗按钮的文案：同一颗按钮承担三件事 —— 取码 / 换一张 / 收起。
 * 不再有第二个入口，所以按钮文字必须自己说清楚现在点它会怎样。
 */
function platformLoginLabel(p) {
  if (platformBusy.value === p.id + ':qr') return '正在获取二维码…'
  const session = qrFor(p.id)
  if (!session) return '扫码登录'
  return session.expired ? '刷新二维码' : '取消扫码'
}

/**
 * 移动端点「未连接」胶囊：手机扫不了自己屏上的码，所以不假装能登，
 * 只弹一句项目里的瞬时提示，告诉用户去电脑上扫码（用户 2026-11-25：
 * 「点击的时候，弹出项目用的提示框：电脑上扫码…」）。
 */
function hintScanOnDesktop(p) {
  notify(`电脑上扫码：打开曲率点「${platformLoginLabel(p)}」，再用手机扫二维码登录${p.name}`, { level: 'info' })
}

/** 那颗按钮点下去：没码就取码，过期就换一张，正在等扫码就收起 */
function onPlatformLoginButton(p) {
  const session = qrFor(p.id)
  if (!session) return startPlatformLogin(p)
  if (session.expired) return restartQr()
  closeQr()
}

/**
 * 刷新连接状态：账号列表 + 各平台歌单一起重来。
 * 「刷新状态」按钮与登录成功后都走它 —— 以前这两件事分散在「账号连接」页，
 * 发现页只读，登录完还得手动切页才看到歌单。
 */
async function refreshAccounts() {
  accountsLoading.value = true
  platformError.value = ''
  invalidateAccountCaches()
  try {
    await loadAccounts()
    await loadRecommendPlaylists()
  } finally {
    accountsLoading.value = false
  }
}

/** 扫码登录第一步：取二维码 → （需要时）前端渲染 → 开轮询 */
async function startPlatformLogin(p) {
  platformBusy.value = p.id + ':qr'
  platformError.value = ''
  try {
    const res = p.id === 'netease' ? await AccountAPI.neteaseQR() : await AccountAPI.qqQR()
    const data = res?.data
    if (!data?.key) throw new Error(res?.message || '未取得二维码')
    // 网易云只给二维码「内容」，要前端渲染成图；QQ 直接给图片 data URL
    let image = data.image || ''
    if (!image && data.url) image = await QRCode.toDataURL(data.url, { width: 400, margin: 1 })
    qr.value = qrSessionView({
      platformId: p.id, platformName: p.name, appName: p.appName, key: data.key, image,
    })
    startQrPolling()
  } catch (e) {
    qr.value = null
    platformError.value = fail('获取登录二维码', e)
  } finally {
    platformBusy.value = ''
  }
}

/** 两秒一轮问后端「扫了吗」；成功或过期就停，成功后自动刷新账号与歌单 */
function startQrPolling() {
  stopQrPolling()
  qrErrLogged = false
  qrPollTimer = setInterval(async () => {
    if (!qr.value) return stopQrPolling()
    try {
      const res = qr.value.platformId === 'netease'
        ? await AccountAPI.neteaseQRCheck(qr.value.key)
        : await AccountAPI.qqQRCheck(qr.value.key)
      if (!res?.data) return
      const view = qrCheckView(qr.value.platformId, res.data)
      Object.assign(qr.value, view)
      if (!view.done) return
      stopQrPolling()
      if (shouldCloseAfterLogin(view)) {
        // 存盘成功才自动关 —— 「授权成功但保存失败」得让用户看清那句话
        setTimeout(closeQr, LOGIN_SUCCESS_CLOSE_MS)
        // 刚登录成功：账号/歌单缓存必须作废，否则这 5 分钟里还显示「未连接」
        invalidateAccountCaches()
        loadAccounts().then(loadRecommendPlaylists)
      }
    } catch (e) {
      if (!qrErrLogged) {
        qrErrLogged = true
        logError('扫码轮询', '轮询登录状态失败', describeError(e))
      }
    }
  }, QR_POLL_MS)
}

function stopQrPolling() {
  if (qrPollTimer) { clearInterval(qrPollTimer); qrPollTimer = null }
}

function closeQr() {
  stopQrPolling()
  qr.value = null
}

/** 二维码过期后换一张（平台、二维码窗都重来一遍） */
function restartQr() {
  const p = platformOf(qr.value?.platformId)
  closeQr()
  if (p) startPlatformLogin(p)
}

const disconnectArmId = ref('')
let disconnectArmTimer = 0
function requestDisconnectPlatform(p) {
  if (disconnectArmId.value !== p.id) {
    disconnectArmId.value = p.id
    clearTimeout(disconnectArmTimer)
    disconnectArmTimer = setTimeout(() => { disconnectArmId.value = '' }, 5000)
    return
  }
  disconnectArmId.value = ''
  clearTimeout(disconnectArmTimer)
  disconnectPlatform(p)
}

/** 登出 = 断开本机凭据（下次要重新扫码）。歌单与账号状态就地清掉，不留幽灵数据 */
async function disconnectPlatform(p) {
  platformBusy.value = p.id + ':disconnect'
  platformError.value = ''
  try {
    await AccountAPI.disconnect(p.id)
    accounts.value = accounts.value.filter((a) => a.provider !== p.id)
    recommendPlaylists.value = { ...recommendPlaylists.value, [p.id]: [] }
    // 断开后别让账号/歌单缓存继续宣称「已连接」
    invalidateAccountCaches()
    await loadAccounts()
  } catch (e) {
    platformError.value = fail('断开账号', e)
  } finally {
    platformBusy.value = ''
  }
}

// 状态控制
const currentMode = ref('discover') // 'discover' | 'chartDetail' | 'playlistDetail' | 'search'
const listColumns = ref(normalizeColumns(loadPref(LIST_COLUMNS_KEY, '0')))
const playlistGridClass = computed(() => listColumnClass(listColumns.value, 'grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5'))
const chartGridClass = computed(() => listColumnClass(listColumns.value, 'grid-cols-1 sm:grid-cols-2 lg:grid-cols-3'))
const stopListColumnsWatch = onPrefChange(LIST_COLUMNS_KEY, (value) => {
  listColumns.value = normalizeColumns(value)
})
/**
 * 加载榜单 / 歌单 / 分享链接 / 推荐失败时的一句原因（显示在发现页，替代原来的 alert）。
 * 声明放在这里而不是文件末尾 —— 多个加载函数都要写它，位置靠前避免 TDZ 风险。
 */
const loadError = ref('')
// 下列选择项都做本地记忆：重新打开应用后仍停留在上次选的站点/分类
// 2026-10-18 用户口径：榜单/歌单两个段合并成「发现 = 歌单」，discover_tab 这个偏好整个删掉。
// 看哪个平台由 services/officialPlatform.js 统一持有（音源管理 → 官方协议里切换）。
const selectedCategory = ref(loadPref('playlist_category', '全部'))
const query = ref('')

// 底部播放栏的搜索入口：它不是本组件的 UI，词从 App.vue 传进来，值一变就跑一次搜索。
// 用 nonce 而不是 watch(barQuery)：同一个词连搜两次（比如清空后再搜）也要能触发。
watch(
  () => props.barSearchNonce,
  (n) => {
    if (!n) return
    query.value = props.barQuery || ''
    handleSearch()
  },
)
const selectedPlatform = ref(loadPref('search_platform', 'all'))

// ── 榜单注入：勾中的榜单会作为在线歌单出现在**飞牛音乐 App** 里 ──
//
// 状态与写回逻辑在 `services/chartInject.js`（模块级单例）—— 因为这个开关不止这里
// 在用：「榜单管理」页要勾选、卡片上要显示「已注入」。各存一份副本就会出现
// 「这边改了、那边还显示旧的」。这里只把它包成模板认识的几个名字。
const {
  ids: chartInjectIds,
  enabled: chartInjectEnabled,
  uiInject: uiInjectEnabled,
  busy: chartInjectBusy,
  error: chartInjectError,
} = chartInject
// 模板里还要读 autoDownloadQuality / savedAt（原来的 ChartManager 页用的是整个对象）——
// 那两处不值得再拆两个名字，直接把整个单例也暴露出来，模板用 `chartInjectState.xxx`。
const chartInjectState = chartInject

/** 榜单卡片 → 配置里的键（`<平台>_<榜单 id>`，与虚拟歌单 guid 的后缀同形） */
function chartInjectKeyOf(chart) {
  return chartInjectKey(chart, selectedChartPlatform.value)
}

function isChartInjected(chart) {
  return chartInjectIds.value.includes(chartInjectKeyOf(chart))
}

/** 卡片右上角那个「+ 注入 / ★ 已注入」 */
function toggleChartInject(chart) {
  toggleChartItem(chart, selectedChartPlatform.value)
}

function clearChartInjects() {
  replaceInjectIds([])
}

// 总开关：关掉**不丢勾选**（后端两个键分开存），所以它和「全部取消」是两个动作。
function toggleChartInjectEnabled() {
  setInjectEnabled(!chartInjectEnabled.value)
}

/**
 * 页面注入开关：关掉后转发层**根本不认领**飞牛自带页面的文档，官方页面逐字节原样
 * —— 这是「注入出问题」时的一键退路。生效时机是**飞牛页面下次加载**（改完刷新飞牛页面）。
 * 界面上这个开关现在住在「榜单管理」页。
 */
function toggleUIInject() {
  setUIInjectEnabled(!uiInjectEnabled.value)
}

/** 读一次服务端配置（模块内部只会真读一次，失败后可在榜单管理页重试） */
function loadChartInject() {
  return loadInjectConfig()
}

// ── 榜单管理面板（原 ChartManager.vue，2026-10-18 融进「榜单」段的一个折叠面板）──
//
// 面板默认收着：这一页是**浏览**用的，用户是来看榜单的，不该被一排开关挡在最上面；
// 要勾选时展开，网格一行都不动。设过一次就记住（下次进来还是展开着的）。
const showInjectPanel = ref(loadBool('chart_inject_panel', false))

/** 「已生效 HH:MM:SS」——保存成功后的小回执 */
const injectSavedText = computed(() => {
  const t = chartInjectState.savedAt?.value
  if (!t) return ''
  return `已生效 ${new Date(t).toLocaleTimeString('zh-CN', { hour12: false })}`
})

/** 全部启用：只对**已经加载出来的**榜单生效（没加载到的平台原样保留，见 applyPlatform） */
function selectAllLoaded() {
  const next = new Set(chartInjectIds.value)
  for (const chart of toplists.value) next.add(chartInjectKeyOf(chart))
  replaceInjectIds([...next])
}

/** 只保留某个平台已加载的榜单（「仅网易云」/「仅 QQ 音乐」） */
function selectOnlyChartPlatform(platformId) {
  if (platformId !== selectedChartPlatform.value) {
    switchChartPlatform(platformId)
  }
  // 切平台后 toplists 会清空重拉，这里先按**当前**已加载的算；拉到新数据后用户再点一次即可
  const kept = chartInjectIds.value.filter((k) => !CHART_PLATFORMS.some((p) => k.startsWith(`${p}_`)))
  const mine = toplists.value.map((c) => chartInjectKeyOf(c))
  replaceInjectIds([...kept, ...mine])
}

// ── 显示首数（可选值由后端 pkg/config 的区间决定，这里只是把常用档位摆出来）──
//
// 为什么不给一个自由输入框：首数是「浏览体验」的旋钮，不是精确配置，几个档位足够；
// 真要写别的数，直接改配置文件也会被 NormalizeChartSize 夹到 [10,300]。
const CHART_SIZE_OPTIONS = [
  { value: 'default', label: `默认（${DEFAULT_CHART_SIZE} 首）` },
  { value: '20', label: '20 首' },
  { value: '30', label: '30 首' },
  { value: '50', label: '50 首' },
  { value: '100', label: '100 首' },
  { value: '200', label: '200 首' },
]

/** 下拉显示的是「全局首数」，0 = 默认 → 用 'default' 这个字符串值（SelectField 只认字符串） */
const chartSizeModelValue = computed(() => {
  const n = Number(chartInject.chartSize?.value) || 0
  return n > 0 ? String(n) : 'default'
})

const chartSizeHint = computed(() => {
  const per = Object.keys(chartInject.chartSizes?.value || {}).length
  if (per) return `另有 ${per} 个榜单独设了首数`
  return '单个榜可在卡片上单独调'
})

function onPickGlobalChartSize(v) {
  setChartSize(v === 'default' ? null : Number(v))
}

/** 这张榜实际显示几首（单榜覆盖 > 全局 > 默认，与后端同一套优先级） */
function chartSizeOf(chart) {
  const key = chartInjectKeyOf(chart)
  const per = chartInject.chartSizes?.value?.[key]
  if (Number(per) > 0) return Number(per)
  const g = Number(chartInject.chartSize?.value) || 0
  return g > 0 ? g : DEFAULT_CHART_SIZE
}

/** 点卡片上的「N 首」：在常用档位里循环，走到头回到「跟随全局」 */
function cycleChartSize(chart) {
  const key = chartInjectKeyOf(chart)
  const ladder = [20, 30, 50, 100, 200, 0]
  const cur = Number(chartInject.chartSizes?.value?.[key]) || 0
  const idx = ladder.indexOf(cur)
  const next = ladder[(idx + 1) % ladder.length]
  return setChartSizeFor(key, next || null)
}

// 音质下载（这几个选项与后端 backend/pkg/downloader 的档位一一对应）
const AUTO_DOWNLOAD_QUALITY_OPTIONS = [
  { value: 'highest', label: '最高音质' },
  { value: 'flac', label: '无损 FLAC' },
  { value: '320k', label: '320K MP3' },
  { value: '128k', label: '128K MP3' },
]

/** 一句话说清当前这一档意味着什么（挂在下拉旁边，不占一整行） */
const autoDownloadQualityHint = computed(() => {
  const q = chartInject.autoDownloadQuality?.value
  if (q === 'flac') return '飞牛里点下载时优先取无损；取不到会退到有损'
  if (q === '320k') return '统一取 320K MP3：体积小、兼容最好'
  if (q === '128k') return '统一取 128K MP3：最省流量'
  return '跟随 App 设置里的音质，不额外干预'
})

// 数据列表
const toplists = ref([])
const playlists = ref([])
const searchResults = ref([])
const activeSongList = ref([])
const currentDetailMeta = ref(null)
/**
 * 当前打开的歌单/榜单（`playlistDetail` 与 `chartDetail` 模式有值）：{ id, source, link, name }。
 *
 * 订阅功能靠它拿到「这是哪个歌单」—— `id` + `source` 归一成 `wy:19723756` 这种稳定 key。
 * 三个入口会设它：精选歌单（`openPlaylistDetail`）、粘贴链接（`openPlaylistByLink`）、
 * **榜单详情（`openChartDetail`）**。
 * ⚠️ **搜索结果不设** —— 搜索结果没有稳定身份（同一关键词每次结果都可能不同），
 * 订阅它没有意义，所以那里仍然只有「一键监控」。
 */
const currentPlaylistRef = ref(null)

// 状态标记
const isLoadingCharts = ref(false)
const isLoadingPlaylists = ref(false)
// 三个分页器各自记忆页容量；列表分页只切展示片，不改动完整曲目队列。
const chartPage = ref(1)
const chartPageSize = ref(normalizePageSize(loadPref('chart_page_size', 24)))
const playlistPage = ref(1)
const playlistPageSize = ref(Math.min(48, normalizePageSize(loadPref('playlist_page_size', 24))))
const playlistTotal = ref(0)
const detailPage = ref(1)
const detailPageSize = ref(normalizePageSize(loadPref('detail_page_size', 24)))
const detailListEl = ref(null)
let playlistRequestId = 0
const visibleToplists = computed(() => displayPage(toplists.value, chartPage.value, chartPageSize.value))
const visibleDetailSongs = computed(() => currentMode.value === 'search' ? activeSongList.value : displayPage(activeSongList.value, detailPage.value, detailPageSize.value))
function changeDisplayPage(kind, page) {
  if (kind === 'chart') chartPage.value = clampPage(page, toplists.value.length, chartPageSize.value)
  else if (kind === 'detail') {
    detailPage.value = clampPage(page, activeSongList.value.length, detailPageSize.value)
    if (detailListEl.value) detailListEl.value.scrollTop = 0
  } else {
    playlistPage.value = Math.max(1, page)
    loadPlaylists(selectedCategory.value, selectedChartPlatform.value)
    if (scrollEl.value) scrollEl.value.scrollTop = 0
  }
}
function changeDisplaySize(kind, size) {
  if (kind === 'chart') {
    chartPageSize.value = size
    chartPage.value = clampPage(chartPage.value, toplists.value.length, size)
  } else if (kind === 'detail') {
    detailPageSize.value = size
    detailPage.value = clampPage(detailPage.value, activeSongList.value.length, size)
  } else {
    playlistPageSize.value = size
    playlistPage.value = 1
    loadPlaylists(selectedCategory.value, selectedChartPlatform.value)
  }
  savePref(`${kind}_page_size`, size)
}
const isLoadingDetail = ref(false)
const isSearching = ref(false)

// ── 搜索结果触底自动加载更多 ──
//
// 分页规则全在 services/searchPaging.js（有测试钉住）：每次**露出 30 条**，
// 后端一页合并回来多少都行（全部平台时是各平台并跑再排序，会多于 30），
// 多的先收在缓冲里慢慢露。停手条件四条：空页 / 不满一页 / 失败 /
// 整页都是重复行（防某个平台不认 page 一直返回同一批）。
const pager = createSearchPager()
// 有一次后端请求在路上（界面只在这一态说「正在加载更多」）
const isLoadingMore = ref(false)
// pager 不是响应式的，hasMore 是它在模板里的投影，每次动完 pager 后同步
const hasMore = ref(false)
const scrollEl = ref(null) // 内容区滚动容器，触底判定挂在它身上

// ── 流式搜索（逐源返回）──
//
// 为什么：/api/search 等全部平台跑完才返回单个 JSON，慢源（musicdl 外挂单源
// 预算 120s）会把整个请求拖过前端 30s 超时 —— 2026-11-03 实测「晴天」全源冷搜
// 107s+。流式版谁先到先展示，慢源超时也如实标出来，不再拖死整个请求。
//
// streamState.active：一次流式搜索在路上。期间 loadMore 的「拉下一页」被挡住
// （pager.hasMore 仍是 true），收尾 endStream() 后才恢复经典的触底翻页。
const streamState = ref({ active: false, platforms: [], arrived: {}, timeouts: [] })
const searchAbort = ref(null)
// 单曲下载前的音质选择（用户取消掉的只是「下载页面的默认音质设置」，不是这里）。
// 2026-11-04 修：这两个 ref 在「搜索逐平台流式返回」那次重构里被连带删掉，
// 但 downloadSingleSong / 模板里的 DownloadQualityModal 仍在使用 —— 点「下载歌曲到 NAS」
// 会抛 ReferenceError: qualityTargetSong is not defined，界面毫无反应（音质弹窗永不出现）。
const showQualityModal = ref(false)
const qualityTargetSong = ref(null)
const searchStatusText = computed(() => {
  const st = streamState.value
  if (!st.active) return ''
  const arrived = Object.keys(st.arrived).length
  const timeouts = st.timeouts.length
  const parts = []
  if (arrived) parts.push(`${arrived} 个源已返回`)
  if (timeouts) parts.push(`${timeouts} 个源超时`)
  return parts.length ? `已收到 ${parts.join('、')}` : '正在等待各音源返回…'
})

// 热门搜索词已按用户要求移除（发现页不再放关键词快捷入口）
// 歌单分类由后端提供（各平台能力不同，没有分类的平台返回空数组 → 前端隐藏筛选条）。
// 网易云的分类 id 就是分类名，QQ 是数字 id，所以 selectedCategory 存的是 **id**。
const playlistCategories = ref([])
const categoriesLoading = ref(false)

// ── 分类筛选条：常用优先排序 + 只露两行 ──

/**
 * 分类使用次数（id → 次数），存窗口记忆。
 *
 * 为什么要排序：平台给的分类常有二三十个（网易云是固定表），而用户实际只反复点其中几个。
 * 按次数降序后，折叠状态下露出的那两行基本就是他会用的。
 */
const categoryUsage = ref(readCategoryUsage())

function readCategoryUsage() {
  try {
    const raw = loadPref('playlist_cat_usage', '')
    const o = raw ? JSON.parse(raw) : null
    return o && typeof o === 'object' && !Array.isArray(o) ? o : {}
  } catch (_) {
    return {}
  }
}

function bumpCategoryUsage(id) {
  if (!id) return
  const next = { ...categoryUsage.value, [id]: (categoryUsage.value[id] || 0) + 1 }
  categoryUsage.value = next
  try {
    savePref('playlist_cat_usage', JSON.stringify(next))
  } catch (_) {
    // 存不下不影响本次排序
  }
}

/**
 * 常用优先：次数降序；次数相同保持平台原顺序（稳定，没用过的不会被打乱）。
 *
 * ⚠️ **选中的那个永远排第一**：折叠只剩一行后，如果当前生效的分类被挤到第二行，
 * 用户就看不到自己在筛什么了 —— 这一条比「严格按使用次数排」更重要。
 */
const sortedCategories = computed(() => {
  const usage = categoryUsage.value
  const sorted = playlistCategories.value
    .map((c, i) => ({ c, i, n: usage[c.id] || 0 }))
    .sort((a, b) => (b.n - a.n) || (a.i - b.i))
    .map((x) => x.c)

  const idx = sorted.findIndex((c) => c.id === selectedCategory.value)
  if (idx > 0) sorted.unshift(sorted.splice(idx, 1)[0])
  return sorted
})

const catExpanded = ref(false)
const catBoxRef = ref(null)
/** 折叠时的最大高度；由**实测行高**算出，不写死 */
const catBoxMaxH = ref('0px')
/** 被折叠隐藏的分类数量 */
const hiddenCatCount = ref(0)

/**
 * 量一次：算出「一行」的高度，以及有多少分类被收起。
 *
 * 为什么不写死高度或数量：chip 宽度随文字长度变，一行能放几个取决于容器宽度与字号 ——
 * 写死会在窄屏或改字号后露馅（多切一行 / 少切一行）。
 */
function measureCategories() {
  const box = catBoxRef.value
  if (!box) return
  const chips = Array.from(box.children)
  if (!chips.length) {
    hiddenCatCount.value = 0
    return
  }
  const rowH = Math.round(chips[0].getBoundingClientRect().height)
  // 折叠成**一行**：第一行 offsetTop 为 0，第二行起都 > 0（+1 容忍亚像素取整）
  hiddenCatCount.value = chips.filter((c) => c.offsetTop > 1).length
  catBoxMaxH.value = `${rowH}px`
}

watch(sortedCategories, () => nextTick(measureCategories))

/** resize 监听句柄（挂载时装、卸载时摘） */
let catResizeHandler = null

async function loadPlaylistCategories(source = selectedChartPlatform.value) {
  const key = detailCache.cacheKey('categories', source, 'list')
  const hit = !!(key && detailCache.read(key))
  // 缓存命中就不显示「分类加载中」的占位 —— 筛选条已经在那儿了，再闪一下像在重拉
  categoriesLoading.value = !hit
  try {
    await swr(
      key,
      'categories',
      async () => {
        const res = await ChartsAPI.playlistCategories(source)
        // 平台不支持分类时返回空数组，这也是有效答案（缓存住，别每次重问）
        return res?.code === 200 ? (res.data?.categories || []) : undefined
      },
      (list) => {
        playlistCategories.value = list
        // 当前选中的分类不在新平台里就回到第一个（通常是「全部」）
        if (list.length && !list.some(c => c.id === selectedCategory.value)) {
          selectedCategory.value = list[0].id
        }
      },
    )
  } catch (_) {
    // 拉不到分类不阻塞页面，只是不显示筛选条
    playlistCategories.value = []
  } finally {
    categoriesLoading.value = false
  }
}

const platformNames = {
  wy: 'wy',
  kg: 'kg',
  tx: 'tx',
  kw: 'kw',
}

const platformIcons = {
  all: '🌐',
  wy: '🔴',
  tx: '🟢',
  kg: '🔵',
  kw: '🟡',
}

const defaultPlatforms = [
  { id: 'kw', name: 'kw', icon: '🟡' },
  { id: 'kg', name: 'kg', icon: '🔵' },
  { id: 'tx', name: 'tx', icon: '🟢' },
  { id: 'wy', name: 'wy', icon: '🔴' },
]

/**
 * 外挂平台（musicdl sidecar，v2.1.83）的显示元数据。
 *
 * 这几个平台**不是** LX 脚本声明的（LX 那套是浏览器里跑的脚本），而是后端
 * 自己接的外挂进程 —— 所以它们的按钮不能只靠 `unionPlatforms` 推出来，
 * 要看配置里 `musicdl_enabled` + `musicdl_sources`。
 *
 * ⚠️ 与后端 `pkg/config` 的 `MusicDLDefaultSources`、sidecar 的 `core.SOURCES`
 * 三处必须对得上（短码是跨进程的键）。
 */
const MUSICDL_PLATFORM_META = {
  mg: { name: '咪咕', icon: '🟠' },
  bq: { name: '千千', icon: '🔷' },
  bi: { name: 'B站', icon: '📺' },
  kg: { name: 'kg', icon: '🔵' },
  kw: { name: 'kw', icon: '🟡' },
}

/** 配置里启用的外挂平台（空数组 = 外挂音源没开） */
const musicdlPlatforms = ref([])

/** 启用池 id（有序）。老路径只给了单个 activeSource 时降级成单元素池。 */
const poolIds = computed(() => (
  Array.isArray(props.activeSourceIds) && props.activeSourceIds.length
    ? props.activeSourceIds
    : (props.activeSource?.id ? [props.activeSource.id] : [])
))

/** 给定平台 → 池里第一个支持它的源（取链用；都不支持则回退池首） */
function sourceIdFor(platform) {
  return lxRuntime.pickSourceForPlatform(poolIds.value, platform)
}

const hasActiveSource = computed(() => {
  if (poolIds.value.length) return true
  if (props.activeSource?.id) return true
  try {
    const cached = localStorage.getItem('fn_active_source_meta')
    if (cached && JSON.parse(cached)?.id) return true
  } catch (_) {}
  return false
})

// 官方协议（后端 pkg/search + pkg/charts）**真正支持**的平台。
//
// ⚠️ 必须按这个白名单过滤，而不是「脚本声明了啥就显示啥」：
// LX 脚本可以声明任意 platform 键，声明之外的（例如某个脚本里写了 'git'）
// 显示成平台按钮后，一点就是后端 400 `不支持的平台 "git"` ——
// 用户看到的是「不支持的源」，完全不知道问题出在脚本上。
const OFFICIAL_PLATFORMS = ['wy', 'tx', 'kg', 'kw']

/**
 * 「官方协议」用的两个平台 —— 决定发现页歌单、榜单段、下载解析看哪个平台的内容。
 *
 * 后端其实四个平台都支持（pkg/charts），但酷狗/酷我的歌单能力较弱
 * （没有分类筛选、榜单结构也简单），界面上不再暴露 —— 少而准比多而杂好。
 * **搜索平台列表不受影响**（那个走 LX 脚本，仍是全部平台）。
 *
 * 2026-10-18 用户口径：这个选择**只**在「音源管理 → 官方协议」里用按钮切换
 * （见 services/officialPlatform.js，模块级单例 + 自己落 localStorage）。
 * 发现页 hero 上那排平台胶囊已经删掉，这里保留一个只读镜像给本组件内部用。
 */
const CHART_PLATFORMS = OFFICIAL_PLATFORM_IDS

// 当前平台：读写在 services/officialPlatform.js（音源管理那页也在改它，两边必须同一份）。
// 这里用带 setter 的 computed 包一层，纯粹是为了让下面几十处 `selectedChartPlatform.value = x`
// 不用改写法 —— 赋值会走 setOfficialPlatform，顺带落盘。
const selectedChartPlatform = computed({
  get: () => officialPlatform.value,
  set: (v) => { setOfficialPlatform(v) },
})

const platforms = computed(() => {
  const list = [{ id: 'all', name: '全网聚合', icon: '🌐' }]
  if (poolIds.value.length) {
    // 池内**并集**：任一启用的源支持该平台，就该能搜（多选激活的语义）
    const supported = lxRuntime.unionPlatforms(poolIds.value)
    const filtered = supported.filter(id => OFFICIAL_PLATFORMS.includes(id))
    if (filtered.length > 0) {
      filtered.forEach(id => {
        list.push({
          id,
          name: platformNames[id] || id,
          icon: platformIcons[id] || '🎵'
        })
      })
      return list
    }
  }
  defaultPlatforms.forEach(p => list.push(p))
  return list
})

/**
 * 最终展示的平台按钮 = 上面那套 ∪ 配置里启用的外挂平台。
 *
 * 单独一个 computed 而不是塞进 `platforms`：那个函数里有三条 return 分支
 * （LX 池有平台 / 池里没有认得的 / 没池），在每条分支里都记得追加一次迟早会漏。
 */
const platformsWithMusicDL = computed(() => {
  const base = platforms.value
  if (!musicdlPlatforms.value.length) return base
  const has = new Set(base.map((p) => p.id))
  const extra = musicdlPlatforms.value
    .filter((id) => !has.has(id))
    .map((id) => ({
      id,
      name: MUSICDL_PLATFORM_META[id]?.name || id,
      icon: MUSICDL_PLATFORM_META[id]?.icon || '🎵',
      musicdl: true, // 模板据此加一个「外挂」提示
    }))
  return extra.length ? [...base, ...extra] : base
})

/** 读一次配置，知道外挂音源开着没、开了哪几个平台。 */
async function loadMusicDLPlatforms() {
  // `/api/config` 每次 mount 读一遍纯属浪费（App.vue 也在读同一份），缓存 5 分钟
  const apply = (cfg) => {
    const c = cfg?.config || cfg?.data || cfg || {}
    if (!c.musicdl_enabled) {
      musicdlPlatforms.value = []
      return
    }
    musicdlPlatforms.value = Array.isArray(c.musicdl_sources) && c.musicdl_sources.length
      ? c.musicdl_sources
      : ['mg'] // 后端空名单 = 默认（只剩咪咕：千千/B站实测不可用）
  }
  try {
    await swr(
      detailCache.cacheKey('config', '', 'app'),
      'accounts',
      async () => (await ConfigAPI.get()) || undefined,
      apply,
    )
  } catch (_) {
    musicdlPlatforms.value = [] // 读不到就当没开（宁可少几个按钮，不要给点不通的）
  }
}

async function switchChartPlatform(pid) {
  // 值没变（点了同一个）也照样重拉一遍，当「刷新」用
  setOfficialPlatform(pid)
  toplists.value = []
  chartPage.value = 1
  playlistPage.value = 1
  playlists.value = []
  // 榜单段与发现段（歌单）都要跟着换 —— 两边的数据源都按平台分。
  loadToplists(pid)
  loadChartInject()
  // 必须先等分类回来：它会纠正 selectedCategory（换平台后旧分类可能不存在），
  // 否则会拿着旧平台的分类去请求新平台。
  await loadPlaylistCategories(pid)
  loadPlaylists(selectedCategory.value, pid)
}

/**
 * 「榜单」段真正在展示什么 —— 也就是那两件事的**唯一一份实现**：
 *   · 这套卡片网格（排行榜单）：发现页里点「排行榜单」胶囊看的，就是它；
 *   · 榜单管理（勾选注入 + 音质下载）：以前是一个独立顶层页 ChartManager.vue。
 *
 * 2026-10-18 用户口径：「发现音乐顶部导航榜单与发现排行榜单重复了吧。融合一下，
 * 保留发现排行榜单的内部卡片 ui，替换到导航榜单……逻辑不要重复」。
 * 于是删掉 ChartManager.vue，把「勾选/注入/音质」收成网格上方一个**折叠面板**，
 * 网格本身一个字节都没重写 —— 导航「榜单」段与页内「排行榜单」胶囊指向同一份 UI，
 * 从结构上就不可能再漂移。
 */
const isChartsSegment = computed(() => props.segment === 'charts')

watch(() => poolIds.value.join(','), (key) => {
  if (!key) return
  const list = lxRuntime.unionPlatforms(poolIds.value).filter(id => id !== 'mg' && id !== 'local')
  // ⚠️ 榜单平台**不再**跟着音源走：它是官方协议的能力（固定 wy/tx），
  // 与 LX 脚本声明哪些平台无关。这里只做「持久化的值已不在列表里就回退」。
  ensureOfficialPlatform()
  // 搜索站点仍要跟着音源校验：换音源后若不再支持上次选的站点，回退到「全网聚合」
  if (list.length > 0 && selectedPlatform.value !== 'all' && !list.includes(selectedPlatform.value)) {
    selectedPlatform.value = 'all'
    savePref('search_platform', 'all')
  }
  // 榜单与歌单都在本组件里（只是段不同），两份数据都补齐。
  if (toplists.value.length === 0) {
    loadToplists(selectedChartPlatform.value)
  }
  // 直接落在榜单段（刷新 / 换端）时也要把注入状态读回来
  loadChartInject()
  if (playlists.value.length === 0) {
    loadPlaylists(selectedCategory.value, selectedChartPlatform.value)
  }
}, { immediate: true })

// 播放模式控制
const playModeIcon = computed(() => {
  if (props.playMode === 'random') return Shuffle
  if (props.playMode === 'loop') return Repeat1
  return Repeat
})

const playModeLabel = computed(() => {
  if (props.playMode === 'random') return '随机播放'
  if (props.playMode === 'loop') return '单曲循环'
  return '顺序播放'
})

function cyclePlayMode() {
  const modes = ['sequence', 'random', 'loop']
  const next = modes[(modes.indexOf(props.playMode) + 1) % modes.length]
  emit('update:play-mode', next)
}

function formatDuration(sec) {
  if (!sec) return '—'
  const m = Math.floor(sec / 60).toString().padStart(2, '0')
  const s = Math.floor(sec % 60).toString().padStart(2, '0')
  return `${m}:${s}`
}

function formatPlayCount(num) {
  if (!num) return '0'
  if (num > 100000000) return (num / 100000000).toFixed(1) + '亿'
  if (num > 10000) return (num / 10000).toFixed(1) + '万'
  return num.toString()
}

// ── 榜单与歌单加载 ──
// 组件在切换导航时会被卸载重建，这里用模块级缓存避免每次回到「发现音乐」都重新请求。
async function loadToplists(platform = selectedChartPlatform.value) {
  const cacheKey = `toplists:${platform}`
  const cached = memGet(cacheKey)
  // 命中就先上屏；TTL 内直接返回，过期了再往下走后台刷新（不清空列表，不闪）
  if (cached && Array.isArray(cached.items)) {
    toplists.value = cached.items
    if (Date.now() - (cached.at || 0) < LIST_TTL) return
  } else {
    isLoadingCharts.value = true
    toplists.value = []
  }
  try {
    // 发现段与榜单段各挂一份 SearchView，两边会并发拉同一份榜单列表 —— 合并成一次
    const res = await detailCache.dedupe(cacheKey, () => ChartsAPI.toplists(platform))
    if (res.code === 200) {
      toplists.value = res.data || []
      if (toplists.value.length) memSet(cacheKey, { items: toplists.value, at: Date.now() })
    }
  } catch (e) {
    console.warn('Failed to load toplists:', e)
    // 刷新失败时留着旧列表，别把已经看得见的榜单清空
    if (!Array.isArray(toplists.value)) toplists.value = []
  } finally {
    isLoadingCharts.value = false
  }
}

async function loadPlaylists(cat = selectedCategory.value, platform = selectedChartPlatform.value, page = playlistPage.value, size = playlistPageSize.value) {
  const cacheKey = `playlists:${platform}:${cat}:${page}:${size}`
  const requestId = ++playlistRequestId
  const cached = memGet(cacheKey)
  // 命中就先上屏；TTL 内直接返回，过期了再后台刷新（网格与分页条都不动，不闪）
  if (cached && Array.isArray(cached.items)) {
    playlists.value = cached.items
    playlistTotal.value = cached.total
    isLoadingPlaylists.value = false
    if (Date.now() - (cached.at || 0) < LIST_TTL) return
  } else {
    isLoadingPlaylists.value = true
    playlists.value = []
  }
  try {
    // 同上：并发两份 SearchView 时只发一次列表请求
    const res = await detailCache.dedupe(cacheKey, () => ChartsAPI.playlists(cat, page, size, platform))
    if (requestId !== playlistRequestId) return
    if (res.code === 200) {
      playlists.value = res.data || []
      // 部分平台不给 total：满页时至少露出下一页；末页按已知的最大下标计数。
      playlistTotal.value = Number(res.total) > 0
        ? Number(res.total)
        : (page - 1) * size + playlists.value.length + (playlists.value.length >= size ? 1 : 0)
      if (playlists.value.length) memSet(cacheKey, { items: playlists.value, total: playlistTotal.value, at: Date.now() })
    } else {
      playlistTotal.value = 0
    }
  } catch (e) {
    console.warn('Failed to load playlists:', e)
    // 刷新失败时留着旧网格，别清空
    if (requestId === playlistRequestId && !Array.isArray(playlists.value)) { playlists.value = []; playlistTotal.value = 0 }
  } finally {
    if (requestId === playlistRequestId) isLoadingPlaylists.value = false
  }
}

function selectPlaylistCategory(cat) {
  selectedCategory.value = cat
  savePref('playlist_category', cat)
  // 记一次使用 —— 「常用优先」排序靠它（见 sortedCategories）
  bumpCategoryUsage(cat)
  playlistPage.value = 1
  loadPlaylists(cat, selectedChartPlatform.value)
}

/**
 * 打开一张榜单（可能来自导航总线的 { chartPreview } 负载）。
 * 平台顺手一起切 —— 回到浏览页时，看到的就该是他刚点的那张榜单所属的平台。
 */
function openChartPreview(item) {
  if (!item?.id) return
  const source = item.source || selectedChartPlatform.value
  if (CHART_PLATFORMS.includes(source) && source !== selectedChartPlatform.value) {
    switchChartPlatform(source)
  }
  openChartDetail({ ...item, source })
}

const offChartNav = onNavigate((view, payload) => {
  if (view !== 'search') return
  if (payload?.chartPreview) openChartPreview(payload.chartPreview)
  // 切视图由 App.vue 的 onNavigate 完成（它是唯一持有 currentView 的地方），本页只消费负载。
})
onUnmounted(offChartNav)

// ── 详情页装载（歌单 / 榜单 / 分享链接共用的唯一入口）────────────────────────
//
// 用户口径：「每次退出再进来都要重新拉一遍」。
// 三个入口原先是各写一遍「activeSongList = [] → await 在线接口 → 再查已下载 →
// 再查订阅」，所以一次重进 = 1 次在线请求 + 1 次已下载 POST + 1 次订阅 GET，
// 而且列表必然先闪一下空白。这里统一收口成「缓存优先 + TTL 内不发请求 + 过期后台刷新」。

const SUB_REFRESH_TTL = 60_000
let subRefreshAt = 0
let subRefreshKey = ''
/** 当前详情页对应的缓存 key（订阅状态变化后要写回这条，见 refreshSubscription） */
let currentDetailKey = ''

/**
 * 查订阅状态，但同一个歌单 60 秒内只问一次。
 * 离开详情时 `watch(currentMode)` 会把 `subscription` 清空，所以**缓存命中的进入路径**
 * 先用 detailCache 里存下的那份顶上（见 loadDetail），不会闪出「未订阅」。
 */
async function refreshSubscriptionThrottled(force = false) {
  const key = subKey.value
  if (!key) return
  const now = Date.now()
  if (!force && key === subRefreshKey && now - subRefreshAt < SUB_REFRESH_TTL) return
  subRefreshKey = key
  subRefreshAt = now
  await refreshSubscription()
}

/**
 * 已下载态（「本地」那半数据）：超过 TTL 才再 POST 一次 /api/download/check。
 * `downloadManager` 里那张 downloadedMap 常驻（组件重建也不丢），所以重进详情
 * 不必再问一遍 —— 68 首的歌单省掉的是一次很大的 payload。
 */
function syncDownloads(key, songs) {
  if (!Array.isArray(songs) || !songs.length) return
  if (key && detailCache.downloadFresh(key)) return
  checkSongsDownloaded(songs)
  if (key) detailCache.markDownloadChecked(key)
}

/**
 * 详情页数据的唯一装载入口。
 *
 * @param {string}   key         detailCache 的 key（空串 = 不缓存，退化成老行为）
 * @param {object}   meta        进入时先挂上的标题/封面（命中缓存时会被缓存里的覆盖）
 * @param {Function} fetchSongs  () => Promise<res>，各入口自己的取数接口
 * @param {Function} applyResult (res) => ({ songs, meta })，各入口特有的额外赋值也在这里做
 * @param {Function} onCacheHit  (entry) => void，命中缓存时补做各入口特有的还原
 * @param {string}   apiMsg      apiError 的兜底文案（'加载失败' / '解析失败'）
 * @param {string}   logTag      操作日志标题
 * @param {Function} logDetail   (res) => string，失败日志里附带的细节
 */
async function loadDetail({ key, meta, fetchSongs, applyResult, onCacheHit, apiMsg = '加载失败', logTag = '加载详情', logDetail }) {
  const cached = key ? detailCache.read(key) : undefined
  const hasCache = !!(cached && Array.isArray(cached.songs) && cached.songs.length)
  currentDetailKey = key || ''

  if (meta) currentDetailMeta.value = meta
  loadError.value = ''

  if (hasCache) {
    // 缓存直接上屏：**不清空列表** → 不闪；分页停在上次看的那一页
    activeSongList.value = cached.songs
    if (cached.meta) currentDetailMeta.value = cached.meta
    detailPage.value = clampPage(cached.page, cached.songs.length, detailPageSize.value)
    isLoadingDetail.value = false
    subscription.value = cached.subscription || null
    if (onCacheHit) onCacheHit(cached)
    syncDownloads(key, cached.songs)
    // 还在 TTL 内 → 一个请求都不发（这才是「重进不再拉一遍」的修复点）
    if (detailCache.isFresh(key)) return
  } else {
    isLoadingDetail.value = true
    activeSongList.value = []
  }

  try {
    const res = await fetchSongs()
    const bad = apiError(res, apiMsg)
    if (bad) {
      if (hasCache) {
        // 后台刷新失败：继续用缓存，别把用户从详情页踢回发现页
        notifyFail(bad)
        logWarn(logTag, bad, logDetail ? logDetail(res) : '')
        return
      }
      currentMode.value = 'discover'
      loadError.value = bad
      logError(logTag, bad, logDetail ? logDetail(res) : '')
      return
    }
    const applied = (await applyResult(res)) || {}
    const songs = Array.isArray(applied.songs) ? applied.songs : []
    if (!songs.length && hasCache) {
      // 刷新回来却是空的（平台偶发空响应 / 临时风控）：保留缓存内容，别把列表清空
      activeSongList.value = cached.songs
      logWarn(logTag, '刷新返回 0 首，继续使用缓存')
      return
    }
    activeSongList.value = songs
    if (applied.meta) currentDetailMeta.value = applied.meta
    if (key && songs.length) {
      detailCache.write(key, {
        songs,
        meta: currentDetailMeta.value || null,
        page: detailPage.value,
        downloadAt: 0,
      })
    }
    syncDownloads(key, songs)
    await refreshSubscriptionThrottled(true)
    // 订阅结果一起存下来：下次命中缓存先用它顶上，不至于闪「未订阅」
    if (key && songs.length) detailCache.write(key, { ...(detailCache.read(key) || {}), subscription: subscription.value || null })
  } catch (e) {
    if (hasCache) {
      notifyFail(fail(logTag, e))
      return
    }
    currentMode.value = 'discover'
    loadError.value = fail(logTag, e)
  } finally {
    if (!hasCache) isLoadingDetail.value = false
  }
}

async function openChartDetail(chart) {
  currentMode.value = 'chartDetail'
  detailPage.value = 1
  currentDetailMeta.value = {
    title: chart.name,
    desc: chart.update_frequency ? `更新频率：${chart.update_frequency}` : '官方排行榜单',
    cover: chart.cover,
  }
  // 榜单也能订阅。平台的榜单 id **本身就是该平台的歌单 id**（网易云飙升榜 19723756、
  // 热歌榜 3778678 —— 与用户手动粘贴的 `playlist?id=` 是同一串数字），
  // 所以榜单与精选歌单走**完全相同**的订阅路径（`target.playlists[{id, source}]`），
  // 后端 `fetchPlaylistRef` 早已支持并有测试。
  //
  // ⚠️ 曾经这里不设 `currentPlaylistRef`，榜单详情只显示旧的「一键监控」——
  // 而那个按钮默认「当前列表」模式、`target: {}` **不绑定任何来源**，
  // 建出来的监控**永远追不到新歌**。用户看到的是「订阅了但新歌不会来」。
  currentPlaylistRef.value = {
    id: chart.id || '',
    source: chart.source || selectedChartPlatform.value || '',
    link: '',
    name: chart.name || '',
  }
  await loadDetail({
    key: detailCache.cacheKey('chart', chart.source || selectedChartPlatform.value, chart.id),
    meta: currentDetailMeta.value,
    apiMsg: '加载失败',
    logTag: '加载榜单曲目',
    logDetail: (res) => `code=${res?.code} message=${res?.message} chart=${chart.id}`,
    fetchSongs: () => ChartsAPI.chartDetail(chart.id, chart.source || selectedChartPlatform.value, chart.name),
    applyResult: (res) => ({ songs: res.data?.songs || [] }),
  })
}

async function openPlaylistDetail(pl) {
  currentMode.value = 'playlistDetail'
  detailPage.value = 1
  currentDetailMeta.value = {
    title: pl.title,
    desc: pl.creator ? `创建者：${pl.creator}` : (pl.description || '精选歌单'),
    cover: pl.cover,
  }
  // 订阅需要知道「这是哪个歌单」：精选歌单只有 id，没有链接，用 id + 平台归一化
  currentPlaylistRef.value = {
    id: pl.id || '',
    source: pl.source || selectedChartPlatform.value || '',
    link: '',
    name: pl.title || '',
  }
  await loadDetail({
    key: detailCache.cacheKey('playlist', pl.source || selectedChartPlatform.value, pl.id),
    meta: currentDetailMeta.value,
    apiMsg: '加载失败',
    logTag: '加载歌单曲目',
    logDetail: (res) => `code=${res?.code} message=${res?.message} playlist=${pl.id}`,
    fetchSongs: () => ChartsAPI.playlistDetail(pl.id, pl.source || selectedChartPlatform.value, pl.title),
    applyResult: (res) => ({ songs: res.data?.songs || [] }),
  })
}

/**
 * 粘贴歌单链接 → 直接打开歌单详情（可整单播放 / 下载）。
 *
 * 用户从各平台 App「复制链接」拿到的是分享链接，直接当关键词搜是搜不到的，
 * 所以这里先判断像不像链接，像就走解析，并给出明确失败原因。
 */
async function openPlaylistByLink(link) {
  currentMode.value = 'playlistDetail'
  detailPage.value = 1
  currentDetailMeta.value = { title: '正在解析歌单链接…', desc: link, cover: '' }
  currentPlaylistRef.value = { id: '', source: '', link, name: '' }
  await loadDetail({
    // 链接可能很长且带时效参数，原串直接当 key 即可（只在内存里）
    key: detailCache.cacheKey('link', '', link),
    meta: currentDetailMeta.value,
    apiMsg: '解析失败',
    logTag: '解析歌单链接',
    logDetail: (res) => `code=${res?.code} message=${res?.message} link=${link}`,
    fetchSongs: () => ChartsAPI.playlistDetailByUrl(link),
    onCacheHit: (entry) => {
      // 命中缓存：currentPlaylistRef 在函数开头被置成空壳了，按缓存里的曲目还原
      const songs = entry.songs || []
      currentPlaylistRef.value = {
        id: '',
        source: songs[0]?.source || '',
        link,
        name: entry.meta?.title || '歌单',
      }
      query.value = ''
    },
    applyResult: (res) => {
      const d = res.data || {}
      const songs = d.songs || []
      const title = d.name || d.title || '歌单'
      currentPlaylistRef.value = { id: '', source: songs[0]?.source || '', link, name: title }
      query.value = ''
      return { songs, meta: { title, desc: `来自分享链接 · ${songs.length} 首`, cover: d.cover || '' } }
    },
  })
  if (!activeSongList.value.length) {
    // 「解析成功但一首都没有」多半不是出错，而是歌单本身为空或需要登录 —— 说清楚即可
    loadError.value = '这个歌单没有解析到曲目 —— 可能是空歌单，或它需要登录才能查看。'
    logWarn('解析歌单链接', '解析到 0 首曲目', link)
  }
}

// ── 搜索处理 ──
// 搜索走**官方协议**（后端 pkg/search），不依赖任何音源脚本，因此这里不设「必须先导入音源」的门槛。
// 只有播放时才需要 LX 协议取直链（见 App.vue 的 playSong）。
async function handleSearch() {
  const q = query.value.trim()
  if (!q) return

  // 粘的是链接 → 按歌单链接解析，不要当关键词去搜
  if (/^https?:\/\//i.test(q)) {
    await openPlaylistByLink(q)
    return
  }

  currentMode.value = 'search'
  detailPage.value = 1
  currentDetailMeta.value = {
    title: `搜索：“${q}”`,
    desc: '跨平台聚合检索',
    cover: '',
  }
  isSearching.value = true
  activeSongList.value = []
  loadError.value = ''
  // 新搜索从第 1 页重新开始；还有没有下一页，等第一页回来才知道
  pager.reset()
  hasMore.value = true

  // 流式优先（source=all 时逐源返回）：partial 到一条展示一批，慢源超时单独
  // 标注、不拖死整个请求；流整体失败且一条都没拿到 → 回退经典 /api/search。
  if (selectedPlatform.value === 'all') {
    const ok = await runStreamSearch(q)
    if (ok) return
    // 落到这里 = 流式失败且 0 结果，走老路兜底
    isSearching.value = true
  }

  try {
    const res = await SearchAPI.search(q, selectedPlatform.value, 1, pager.pageSize)
    const bad = apiError(res, '搜索失败')
    if (bad) {
      currentMode.value = 'discover'
      hasMore.value = false // 失败即停
      loadError.value = bad
      logError('搜索', bad, `code=${res?.code} message=${res?.message} q=${q}`)
      return
    }
    // 第 1 页整批交给 pager：露出前 30 条，多的先收进缓冲
    const rows = pager.start(res.data?.list || [])
    // 操作日志：搜索成功也留痕（2026-10-26 用户口径）；失败路径本就有 logError。
    logInfo('搜索', `「${q}」第 1 页 ${(res.data?.list || []).length} 首（${selectedPlatform.value || '全部平台'}）`)
    searchResults.value = rows
    activeSongList.value = searchResults.value
    hasMore.value = pager.hasMore
    checkSongsDownloaded(activeSongList.value)
    // 第一页可能不足一屏（大屏、紧凑行），那样根本没有滚动事件可触发 —— 主动量一次
    nextTick(() => maybeLoadMore())
  } catch (e) {
    currentMode.value = 'discover'
    hasMore.value = false // 失败即停
    loadError.value = fail('搜索', e)
  } finally {
    isSearching.value = false
  }
}

/**
 * 流式搜索（/api/search/stream）：谁先到先展示谁。
 *
 * 返回 true = 流式按设计收尾（哪怕部分源超时、哪怕 0 条 —— 这时界面会显示
 * 「未找到相关歌曲」而不是报错）；返回 false = 流本身没跑成（非 2xx / 网络
 * 中断）且一条结果都没拿到，调用方应回退经典 /api/search。
 */
async function runStreamSearch(q) {
  streamState.value = { active: true, platforms: [], arrived: {}, timeouts: [] }
  // 新的一次搜索先掐掉上一条流（快速连搜 / 切词的场景）
  searchAbort.value?.abort()
  const ctrl = new AbortController()
  searchAbort.value = ctrl

  let gotAny = false
  let streamFailed = false
  const appendRows = (rows) => {
    if (!rows.length) return
    gotAny = true
    searchResults.value = [...searchResults.value, ...rows]
    activeSongList.value = searchResults.value
    hasMore.value = pager.hasMore
    checkSongsDownloaded(rows)
    nextTick(() => maybeLoadMore())
  }

  await SearchAPI.streamSearch(q, { source: 'all', signal: ctrl.signal }, (ev) => {
    const st = streamState.value
    switch (ev.type) {
      case 'meta':
        st.platforms = ev.platforms || []
        break
      case 'partial': {
        st.arrived[ev.platform] = true
        appendRows(pager.push(ev.list || []))
        break
      }
      case 'platform_timeout':
        st.timeouts.push(ev.platform)
        logWarn('搜索', `源 ${ev.platform} 预算内未返回，已跳过`, `q=${q}`)
        break
      case 'error':
        streamFailed = true
        break
      default:
        break
    }
  })

  pager.endStream()
  hasMore.value = pager.hasMore
  const st = streamState.value
  const timedOut = st.timeouts.length
  logInfo('搜索', `「${q}」流式完成：${Object.keys(st.arrived).length} 个源返回、${timedOut} 个源超时、合计 ${searchResults.value.length} 首`)
  streamState.value = { ...st, active: false }
  isSearching.value = false

  // 流本身没跑成（error 事件）且一条结果都没有 → 告诉调用方走老路兜底
  if (streamFailed && !gotAny) {
    searchResults.value = []
    activeSongList.value = []
    pager.reset()
    return false
  }
  if (!gotAny) {
    // 有超时源时，无法判断这些源是否有匹配结果。
    loadError.value = timedOut
      ? `${timedOut} 个音源超时未返回（${st.timeouts.join(' / ')}），目前没有找到歌曲，可稍后重试。`
      : ''
  }
  return true
}

/** 用户主动停止这条流式搜索（停止按钮）：已到的结果保留，收尾不再等。 */
function stopStreamSearch() {
  searchAbort.value?.abort()
}

/**
 * 触底时再露一批 / 拉下一页。
 *
 * 两步走：缓冲里还有货就直接露出 30 条（**不打后端**），缓冲空了才发请求。
 * 停手条件四条（空页 / 不满一页 / 失败 / 整页都是重复行）都在 pager 里，
 * 任一出现 pager.hasMore 就是 false，之后再滚到底也不会打后端。
 */
async function loadMore() {
  if (isLoadingMore.value || isSearching.value) return
  // 只有搜索结果分页；榜单 / 歌单 / 详情都是整份给的，不分页
  if (currentMode.value !== 'search') return
  // 流式搜索在路上时不打下一页：各源还在陆续到货，翻页等 endStream 之后再开始
  if (streamState.value.active) return
  const q = query.value.trim()
  if (!q) return

  // ── 第一步：先露出缓冲里的下一批 ──
  if (pager.buffered > 0) {
    const rows = pager.reveal()
    if (rows.length) {
      searchResults.value = [...searchResults.value, ...rows]
      activeSongList.value = searchResults.value
      hasMore.value = pager.hasMore
      checkSongsDownloaded(rows)
      // 这一批可能还不满一屏，接着量
      nextTick(() => maybeLoadMore())
    }
    return
  }

  // ── 第二步：缓冲空了才拉后端 ──
  if (!pager.beginFetch()) {
    hasMore.value = pager.hasMore
    return
  }
  isLoadingMore.value = true
  const next = pager.page + 1
  try {
    const res = await SearchAPI.search(q, selectedPlatform.value, next, pager.pageSize)
    const bad = apiError(res, '加载更多结果失败')
    if (bad) {
      pager.finishFetch(null) // 失败即停
      logError('搜索', bad, `code=${res?.code} message=${res?.message} q=${q} page=${next}`)
      return
    }
    const rows = pager.finishFetch(res.data?.list || [])
    if (rows.length) {
      searchResults.value = [...searchResults.value, ...rows]
      activeSongList.value = searchResults.value
      checkSongsDownloaded(rows)
      nextTick(() => maybeLoadMore())
    }
  } catch (e) {
    pager.finishFetch(null) // 失败即停
    logError('搜索', fail('加载更多结果', e), `q=${q} page=${next}`)
  } finally {
    hasMore.value = pager.hasMore
    isLoadingMore.value = false
  }
}

/**
 * 距底 300px 以内就算到底，提前拉下一页 —— 别让人滚到最底下干等一拍。
 * 内容不足一屏（根本滚不动）时也算到底，否则短列表会卡住不再加载。
 */
function maybeLoadMore() {
  const el = scrollEl.value
  if (!el) return
  if (el.scrollHeight - el.scrollTop - el.clientHeight < 300) loadMore()
}

function switchPlatform(p) {
  selectedPlatform.value = p
  savePref('search_platform', p)
  if (query.value.trim()) {
    handleSearch()
  }
}

function resetToDiscover() {
  query.value = ''
  currentMode.value = 'discover'
  activeSongList.value = []
  searchResults.value = []
  // 分页状态一并复位：缓冲里的行不留下一次搜索
  pager.reset()
  hasMore.value = false
  currentDetailMeta.value = null
  // 在途的流式搜索一并停掉：词都清了，结果不该再陆续冒出来
  searchAbort.value?.abort()
  streamState.value = { active: false, platforms: [], arrived: {}, timeouts: [] }
}

/**
 * 点了顶部的「发现 / 榜单」段 → 一定回到**浏览**态。
 *
 * 少了这一步就会出现「点了榜单没反应」：搜索结果（`currentMode === 'search'`）与
 * 榜单详情都是 `v-else` 分支，只要 currentMode 不回到 discover，切段只换了高亮，
 * 页面内容纹丝不动 —— 用户看到的就是「这个按钮坏了」。
 * 详情页同理：从榜单段切回发现段不该还停在上一张榜单里。
 */
watch(() => props.segment, (seg, prev) => {
  if (seg === prev) return
  if (currentMode.value !== 'discover') resetToDiscover()
  // 换到榜单段时按需补一次数据（本组件可能一直是「发现」段，从没拉过榜单）
  if (seg === 'charts' && toplists.value.length === 0) {
    loadToplists(selectedChartPlatform.value)
  }
  // 榜单段的开关状态每次进来都刷一遍（别的地方可能改过）
  if (seg === 'charts') loadChartInject()
})

// ── 播放触发 (关键：点击单曲带上完整歌单上下文，自动顺序播放本歌单/榜单所有歌曲) ──
function playSong(song, idx) {
  emit('play', {
    song,
    playlist: [...activeSongList.value],
    index: idx !== undefined ? idx : activeSongList.value.findIndex(s => s.id === song.id)
  })
}

function playAllSongs() {
  if (!activeSongList.value.length) return
  emit('play-all', {
    songs: [...activeSongList.value],
    startIndex: 0
  })
}

// ── 下载与状态同步 ──
function checkSongsDownloaded(songs) {
  downloadManager.checkSongsDownloaded(songs)
}

// 后台回执 → 一句诚实的提示。
//
// 2026-12-03 修复：以前 addSong 之后立刻 `notifyOk('已将…加入队列')`，可那句话在
// 提交之前就说了 —— 后台回 no_channel / 队列已满时不收，用户看到的是「已加入」
// 加任务列表里一条失败（或者干脆什么都没有）。现在等 submitProvisional 的汇总，
// 按 added / duplicate / skipped 分开说。
function reportEnqueue(receipt, { count = 1, label = '', suffix = '' } = {}) {
  Promise.resolve(receipt).then((r) => {
    const res = r || {}
    const added = res.added || 0
    const dup = res.duplicate || 0
    const skipped = res.skipped || 0
    const subject = label || `这 ${count} 首`
    if (res.error) {
      notifyFail(`后台没有接收${subject}：${res.error}`)
      return
    }
    if (!added && !dup && !skipped) {
      notifyFail(`后台没有返回入队结果，请到下载页确认${subject}是否在队列里`)
      return
    }
    if (!added && dup && !skipped) {
      notify(`${subject}已经在下载队列里了`)
      return
    }
    if (added && !dup && !skipped) {
      notifyOk(count > 1 ? `已加入 ${added} 首歌曲到后台下载队列` : `已将${subject}加入后台下载队列${suffix}`)
      return
    }
    const parts = []
    if (added) parts.push(`加入 ${added} 首`)
    if (dup) parts.push(`已在队列 ${dup} 首`)
    if (skipped) parts.push(`后台未接收 ${skipped} 首（原因见下载页任务）`)
    const text = parts.join('，')
    if (added) notifyOk(text)
    else notifyFail(text)
  }).catch((e) => {
    notifyFail(`提交到后台失败：${e?.message || '未知错误'}`)
  })
}

function downloadSingleSong(song) {
  // 取音在后台做：浏览器没导入洛雪音源，不代表这一首下不了 —— 后端原生渠道、
  // 服务端洛雪宿主、外挂池任意一条可用就够。所以这里不再按「浏览器有没有音源」
  // 硬拦（2026-12-03 修复），只拦「后台明确报告不可用」这一种，其余交给回执。
  const blocked = downloadManager.enqueueBlockReason.value
  if (blocked) {
    notifyFail(`后台下载当前不可用：${blocked}`)
    return
  }
  // NAS 本地曲目不涉及在线音质，直接入队
  if (song.source === 'nas') {
    const { done } = downloadManager.addSongWithReceipt(song, sourceIdFor(song.source), false)
    reportEnqueue(done, { label: `《${song.name}》` })
    return
  }
  // 在线曲目：先让用户确认音质（档位来自官方协议的真实查询结果）
  // 2026-10-26 复查：这是「这一首用什么音质」的一次性选择，不是「下载页面的默认音质设置」——
  // 用户要去掉的是后者（与系统设置重复），所以这里保留。
  qualityTargetSong.value = song
  showQualityModal.value = true
}

function onQualityConfirm({ quality, remember }) {
  const song = qualityTargetSong.value
  if (!song) return
  const blocked = downloadManager.enqueueBlockReason.value
  if (blocked) {
    notifyFail(`后台下载当前不可用：${blocked}`)
    return
  }
  if (remember) downloadManager.setAllQuality(quality)
  const { done } = downloadManager.addSongWithReceipt(song, sourceIdFor(song.source), false, quality)
  const tip = isHighestQuality(quality) ? '' : ` · ${qualityLabel(quality)}`
  reportEnqueue(done, { label: `《${song.name}》`, suffix: tip })
}

function batchDownloadAll() {
  const list = activeSongList.value
  if (!list.length) return

  const blocked = downloadManager.enqueueBlockReason.value
  if (blocked) {
    notifyFail(`后台下载当前不可用：${blocked}`)
    return
  }
  // 批量：每首按自己的平台挑源（池有序 → 命中优先级最高的那个）
  const { tasks, done } = downloadManager.addBatchWithReceipt(
    list, poolIds.value[0] || '', false, (song) => sourceIdFor(song.source),
  )
  if (!tasks.length) {
    notify(`这 ${list.length} 首都已经在下载队列里了`)
    return
  }
  reportEnqueue(done, { count: tasks.length })
}

onMounted(async () => {
  // 旧版本可能把平台持久化成 kw/kg，这两个已不在官方协议平台列表里 ——
  // 不纠正的话会出现「一个平台都没高亮」，而且请求的还是隐藏平台。
  // 纠正逻辑收在 services/officialPlatform.js（音源管理那页也读它，必须同一份）。
  ensureOfficialPlatform()

  // 外挂平台（musicdl）的按钮要看配置才知道该不该出现 —— 不等它，页面照常先渲染
  loadMusicDLPlatforms()
  loadToplists(selectedChartPlatform.value)
  loadPlaylists('全部', selectedChartPlatform.value)
  loadPlaylistCategories(selectedChartPlatform.value)
  // 双平台推荐：先拿连接状态，再拉各平台歌单（未连接时接口会报错，静默忽略）
  loadAccounts().then(loadRecommendPlaylists).finally(() => markLoaded('search'))

  // 分类条的两行折叠是按容器宽度量的 —— 窗口变宽变窄后要重量一次
  catResizeHandler = () => nextTick(measureCategories)
  window.addEventListener('resize', catResizeHandler)

  // 触底自动加载更多：滚动容器是内容区自己（不是 window），监听挂在它身上
  scrollEl.value?.addEventListener('scroll', maybeLoadMore, { passive: true })
})

onUnmounted(() => {
  stopListColumnsWatch()
  if (catResizeHandler) window.removeEventListener('resize', catResizeHandler)
  scrollEl.value?.removeEventListener('scroll', maybeLoadMore)
  stopQrPolling()
  clearTimeout(disconnectArmTimer)
  // 在途的流式搜索一并停掉（页面常驻不卸载是常态，但防御性收口不亏）
  searchAbort.value?.abort()
})

// ── 页面现在**常驻**（SwipePager 不再卸载）──
// ⚠️ 2026-10-17：原实现挂在 onActivated/onDeactivated 上 —— SwipePager 没有 KeepAlive，
// 那两个钩子从来不会触发（死代码）。改成 watch 导航总线的共享 currentView：
// ① 切走时停掉二维码轮询：不然它在后台每 2 秒继续打后端，结果没人看。
// ② 切回来时按 TTL 决定要不要静默刷新（stale-while-revalidate）：
//    先显示缓存（不闪骨架屏），超过 TTL 再在后台拉一遍、原地替换。
watch(currentView, (v, prev) => {
  if (prev === 'search' && v !== 'search') {
    stopQrPolling()
    return
  }
  if (v !== 'search') return
  if (!isStale('search')) return
  loadToplists(selectedChartPlatform.value)
  loadPlaylists(selectedCategory.value, selectedChartPlatform.value)
  loadPlaylistCategories(selectedChartPlatform.value)
  loadAccounts().then(loadRecommendPlaylists).finally(() => markLoaded('search'))
})

// ── 订阅更新（歌单详情）──
// 用户视角的「订阅」= 监控（自动下载）+ 推送（同步飞牛）两条任务一起管，
// 这里只做 facade，细节见 services/subscribe.js。
const subscription = ref(null)
const subscribingSub = ref(false)
const togglingSub = ref(false)
const subNotice = ref('')
const subNoticeTone = ref('ok')

const subKey = computed(() => playlistKey(currentPlaylistRef.value || {}))

// 订阅时勾选的两个能力位（下载到本地曲库 / 同步到飞牛歌单）。
// 选择记在服务端偏好里 —— 多数人每次都勾同样的东西，不该每次重选。
const showSubDialog = ref(false)
const subForm = ref({ download: true, fnos: true })
const subFnosReady = ref(true)

const SUB_CAPS_KEY = 'subscribe_caps'

function loadSubCaps() {
  const parts = String(loadPref(SUB_CAPS_KEY, 'download,fnos') || '')
    .split(',')
    .map((s) => s.trim())
  return { download: parts.includes('download'), fnos: parts.includes('fnos') }
}

function saveSubCaps(caps) {
  const parts = []
  if (caps.download) parts.push('download')
  if (caps.fnos) parts.push('fnos')
  savePref(SUB_CAPS_KEY, parts.join(','))
}

/**
 * 打开订阅弹窗：回填上次的选择，并探一次飞牛。
 *
 * ⚠️ 飞牛没连上时「同步飞牛」置灰，同时在说明里写清去哪登录 ——
 * 直接静默去掉用户上次的勾会让人以为界面坏了。
 */
async function openSubDialog() {
  subNotice.value = ''
  const caps = loadSubCaps()
  subForm.value = { download: caps.download, fnos: caps.fnos }
  showSubDialog.value = true
  subFnosReady.value = await fnosReady()
  if (!subFnosReady.value) subForm.value.fnos = false
  // 兜底：两个都没勾上（如上次只勾飞牛、这次飞牛没连上）→ 至少留一项
  if (!subForm.value.download && !subForm.value.fnos) subForm.value.download = true
}

// 离开歌单/榜单详情就清空订阅状态，避免按钮残留上一个歌单的「已订阅」。
// ⚠️ 这里必须把 `chartDetail` 也放行 —— 榜单现在是可订阅的（见 `openChartDetail`），
// 漏掉它会让榜单详情一进去就被清空、按钮闪一下又变回「订阅更新」。
watch(currentMode, (m) => {
  if (m !== 'playlistDetail' && m !== 'chartDetail') {
    currentPlaylistRef.value = null
    subscription.value = null
    subNotice.value = ''
    // 已经离开详情：别再拿新状态去写回上一张歌单的缓存条目
    currentDetailKey = ''
  }
})

/** 查当前歌单订阅了没有（按归一化歌单标识匹配监控与推送任务） */
async function refreshSubscription() {
  subscription.value = null
  if (!subKey.value) return
  try {
    subscription.value = await findSubscription(subKey.value)
  } catch (_) { /* 忽略：按未订阅展示 */ }
  // 订阅/取消订阅后这里拿到的才是真值 —— 写回缓存，下次进同一歌单直接显示对的状态
  if (currentDetailKey) detailCache.markSubscription(currentDetailKey, subscription.value)
}

/**
 * 订阅当前歌单：按勾选建「监控（自动下载）」「推送（同步飞牛）」。
 *
 * 把当前列表作为基线一起上报，省得后端下一轮再抓一次；首轮只登记不下载。
 * 勾选由弹窗决定（`subForm`），并记住上次选择 —— 多数人每次都勾同样的东西。
 */
async function subscribeCurrent() {
  const ref0 = currentPlaylistRef.value
  if (!ref0 || subscribingSub.value) return
  if (!subForm.value.download && !subForm.value.fnos) {
    subNotice.value = '请至少选一项：下载到本地曲库 / 同步到飞牛歌单'
    subNoticeTone.value = 'error'
    return
  }

  subscribingSub.value = true
  subNotice.value = ''
  try {
    const songs = activeSongList.value
      .map((s) => ({
        source: s.source || 'wy',
        id: s.songmid || s.id || '',
        name: s.name || '',
        artist: s.singer || '',
        album: s.album || '',
        duration: s.interval || s.duration || 0,
        cover: s.cover || '',
      }))
      .filter((s) => s.id && s.name)

    const res = await subscribePlaylist({
      link: ref0.link,
      id: ref0.id,
      source: ref0.source,
      name: ref0.name,
      songs,
      wantDownload: subForm.value.download,
      wantFnos: subForm.value.fnos,
    })
    if (!res.ok) {
      subNotice.value = res.error
      subNoticeTone.value = 'error'
      logError('订阅歌单', res.error, `key=${subKey.value}`)
      return
    }
    // 只有真的建成了才记住这次的选择（失败时别把偏好带偏）
    saveSubCaps(subForm.value)
    showSubDialog.value = false
    subNotice.value = res.message
    subNoticeTone.value = 'ok'
    await refreshSubscription()
  } catch (e) {
    subNotice.value = fail('订阅歌单', e)
    subNoticeTone.value = 'error'
  } finally {
    subscribingSub.value = false
  }
}

/** 停止 / 恢复更新：两条任务一起改，已下载的文件与飞牛歌单都保留 */
async function toggleCurrentSubscription() {
  const sub = subscription.value
  if (!sub || togglingSub.value) return

  togglingSub.value = true
  subNotice.value = ''
  try {
    const next = !sub.active
    await setSubscriptionEnabled(sub, next)
    await refreshSubscription()
    subNotice.value = next
      ? '已恢复更新，会继续自动下载新增曲目并同步飞牛歌单'
      : '已停止更新。已下载的文件和飞牛歌单都保留，随时可以恢复'
    subNoticeTone.value = 'ok'
  } catch (e) {
    subNotice.value = fail('更新订阅状态', e)
    subNoticeTone.value = 'error'
  } finally {
    togglingSub.value = false
  }
}

// ── 一键监控 ──
const showMonitorDialog = ref(false)
const creatingMonitor = ref(false)
const monitorMsg = ref('')
const monitorOk = ref(false)
const monitorForm = ref({ name: '', mode: 'current', link: '', interval: 360 })

function openMonitorDialog() {
  monitorMsg.value = ''
  const base = query.value.trim() || activeSongList.value[0]?.name || '新监控'
  monitorForm.value = {
    name: `监控 · ${base}`.slice(0, 40),
    mode: 'current',
    link: '',
    interval: 360,
  }
  showMonitorDialog.value = true
}

async function createMonitorFromList() {
  const list = activeSongList.value
  if (!list.length) return

  creatingMonitor.value = true
  monitorMsg.value = ''
  try {
    // 1) 先建监控
    const target = {}
    if (monitorForm.value.mode === 'playlist' && monitorForm.value.link.trim()) {
      target.playlists = [{ link: monitorForm.value.link.trim() }]
    }
    // 「当前列表」模式不绑定链接，改为注入上报曲目

    const res = await MonitorAPI.create({
      name: monitorForm.value.name,
      kind: 'playlist',
      target,
      quality: 'lossless',
      interval_minutes: monitorForm.value.interval,
      auto_download: true,
      embed: true,
      enabled: true,
    })
    const bad = apiError(res, '创建失败')
    if (bad) {
      monitorOk.value = false
      monitorMsg.value = bad
      logError('建立定时监控', bad, `code=${res?.code} message=${res?.message}`)
      return
    }

    const mid = res.data.id

    // 2) 把当前列表作为基线曲目上报，这样首轮不用等网页端再抓一次
    const songs = list.map(s => ({
      source: s.source || 'kw',
      id: s.songmid || s.id || '',
      name: s.name || '',
      artist: s.singer || '',
      album: s.album || '',
      duration: s.interval || s.duration || 0,
      cover: s.cover || '',
    })).filter(s => s.id && s.name)

    if (songs.length) {
      try {
        await MonitorAPI.discover(mid, { songs })
      } catch (_) { /* 上报失败不阻塞创建，下轮可由网页端补报 */ }
    }

    monitorOk.value = true
    monitorMsg.value = `已订阅，先记下现有 ${songs.length} 首。之后发现新歌会自动下载`
    setTimeout(() => { showMonitorDialog.value = false }, 1800)
  } catch (e) {
    monitorOk.value = false
    monitorMsg.value = fail('建立定时监控', e)
  } finally {
    creatingMonitor.value = false
  }
}

</script>

<style scoped>
/* 详情页分页：压缩触屏按钮与行距，列表继续占据剩余空间，
   底部导航/播放条的避让统一交给容器的 .ys-bottom-clear*（见下方）。 */
.ys-detail-pager { padding-top: 0.75rem; }
@media (hover: none) and (pointer: coarse) {
  .ys-detail-pager { gap: 0.5rem 0.75rem; padding-top: 0.75rem; }
  .ys-detail-pager :deep(.ys-page-button) { min-width: 1.75rem; height: 1.75rem; }
}

/* ── 底部留白：给固定播放条（`PlayerBar` 是 `fixed bottom-0`）让位 ─────────────
 *
 * 用户口径：「Discover playlist 底部空白高度不对」。
 * 根因：内容末端用 `style.css` 的 `.pb-dock`（触屏 `calc(5rem + var(--dock-h))`）
 * 与 `pb-28 / sm:pb-24` 写死留白，但播放条**只在有歌时才渲染**
 * （`PlayerBar.vue` 的 `hasPlayerBar = !collapsed && !!currentSong`）。
 * 实测 1440×900 无播放时，分页条下方到卡片底部是整整 96px 纯空白；真机触屏
 * 是 168px（后已收紧到 136px）而播放条实际只占 ≈128px —— 多出来的那几十 px
 * 就是用户看到的「空白高度不对」。
 *
 * 改法：不写死高度，读 `--pb-clear`（由播放条按「自己现在到底占多少」维护，
 * 没在播歌时置 0）。**fallback 等于当前的全局取值**（触屏 `5rem + dock`、
 * 桌面 `pb-28/sm:pb-24`），所以在播放条接上这个变量之前，视觉与改动前完全一致，
 * 也可随时回退。谁改了 `style.css` 的 `.pb-dock`，这三行 fallback 要同步改。
 */
.ys-bottom-clear { padding-bottom: var(--pb-clear, 7rem); }
.ys-bottom-clear-tight { padding-bottom: var(--pb-clear, 1rem); }
@media (min-width: 640px) {
  .ys-bottom-clear { padding-bottom: var(--pb-clear, 6rem); }
  .ys-bottom-clear-tight { padding-bottom: var(--pb-clear, 6rem); }
}
@media (hover: none) and (pointer: coarse) {
  /* 与 style.css 里 `.pb-dock`（当前是 calc(5rem + var(--dock-h))）保持一致：
     这两处谁改了数值，另一处必须同步，否则发现页会比别的视图多留一块空白。 */
  .ys-bottom-clear,
  .ys-bottom-clear-tight { padding-bottom: var(--pb-clear, calc(5rem + var(--dock-h))); }
}
</style>
