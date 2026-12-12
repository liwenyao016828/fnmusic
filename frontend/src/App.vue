<template>
  <!--
    ⚠️ 根容器以前是 `h-screen w-screen`：移动端浏览器地址栏会把 100vh 的一部分占掉，
    底部播放条被顶到可视区之外（露一半或整条看不见）；`w-screen` 还会在 iOS 上横向溢出。
    改成 `.app-viewport`（style.css 里的 100dvh）—— 手机横竖屏、地址栏收起/展开都跟着走。

    2026-10-17 导航框架重做（用户口径：「整体导航栏及内部功能交互逻辑还是不对，
    做一个适配我的功能的 ui 框架」）：
      · 桌面（sm+）＝**左侧栏**：品牌（点开开放接口抽屉）→ 分组导航（听 / 管 / 配置）
        → 底部音源胶囊 + 播放器入口。顶栏导航条整个退役。
      · 手机＝精简顶栏（品牌 + 音源 + 播放器）+ **底部标签栏**（4 个高频视图 + 「更多」）。
        次要入口（整理 / 音源 / 账号 / 系统）收进「更多」**右侧抽屉**——
        用户口径：「说『样式』指的是呈现方式，不是位置；次要入口要做右侧抽屉」。
      · 顶层视图 8 个，注册表在 services/navViews.js（单一数据源）；SwipePager 仍是
        内容宿主，滑动顺序 = 注册表顺序。
      · `--dock-h`（style.css）＝手机底部标签栏总高（桌面 0）。PlayerBar / FeedbackHost /
        各页底部留白全部叠加它避让，不再各写各的魔数。
      · 原「导航密度三档」机制（fitNavDensity）删除：侧栏放得下全名，不再需要实测降档。
  -->
  <div class="app-viewport flex w-full flex-col overflow-hidden bg-[var(--ys-chrome)] font-sans text-[var(--ys-text)] select-none">

    <!-- ── Immersive Player (shown when playing) ── -->
    <ImmersivePlayer
      v-if="showImmersive && currentSong"
      :current-song="currentSong"
      :is-playing="isPlaying"
      :current-time="currentTime"
      :duration="duration"
      :lyric-data="lyricData"
      :trans-data="transData"
      :playlist-count="playlist.length"
      :play-mode="playMode"
      :playlist="playlist"
      :current-index="currentIndex"
      @update:play-mode="val => playMode = val"
      @collapse="showImmersive = false"
      @toggle-play="togglePlay"
      @prev="playPrev"
      @next="playNext"
      @seek="onSeek"
      @volume-change="onVolumeChange"
      @select-track="playFromQueue"
      @clear-playlist="clearPlaylist"
    />

    <!-- ════════════ 顶部一条栏：品牌 +（手机端）当前页面名 + 音源 ════════════
         2026-10-18 用户口径：「页面最顶部，把发现音乐、本地曲库等页面名，移到 logo 和
         音源管理那行去」——所以页面名**只**出现在这一条栏里，各页内容区不再重复写标题
         （PageShell / SearchView 的自带标题都已撤掉）。
         2026-10-23 追加：「去掉桌面端」——桌面端有侧栏高亮指路，这一格的标题已按
         `sm:hidden` 收敛到手机端，详见下面 h1 上方的注释。
         ⚠️ 2026-10-29 修正：品牌按钮**不再是**「开放接口」入口 —— 按 10-28 的口径
         （「原来的 api 接口页面改为弹窗放在设置，免责声明旁边」，见 ApiModal.vue 头注释），
         开放接口已经搬到「设置 → 关于」里的按钮，左上角这颗改成 **AI 助手入口**。
         这条注释曾是旧口径，我按文件整份回退时把它一起带回来了，按钮的 @click 于是
         又指回 showApiDrawer（用户看到的就是「logo 怎么又退回之前的接口了」）。
         2026-10-29 再改：右上角那颗 Sparkles 小按钮已删，AI 助手**只**从左上角这颗进；
         品牌图标本身也换成了 AI 弹窗同款的光球（.ys-ai-orb-icon），带呼吸动画。
         ⚠️ `pt-safe` 挂 header、真实内边距挂内层 div —— 两者挂同一元素会互相覆盖。 -->
    <!--
      顶栏只服务**手机端**（品牌/AI 入口、当前页名、音源胶囊、播放器入口全带 sm:hidden）。
      2026-10-30 修：这层 `<header>` 自己没写 sm:hidden，于是桌面端留下一条
      56px + 1px 底边线的**空白站位**——用户看到的「页面离顶点还有段距离」就是它。
      桌面端「我在哪」由左侧栏高亮回答，不需要顶栏；整块直接隐藏，内容从顶点开始。
    -->
    <header class="pt-safe z-20 shrink-0 border-b border-[var(--ys-border)] bg-[var(--ys-surface-glass)] backdrop-blur-xl backdrop-saturate-150 sm:hidden">
      <div class="flex h-[52px] items-center gap-2 px-3 sm:h-[56px] sm:px-5">
        <button
          type="button"
          class="brand-halo brand-halo--ai group flex shrink-0 cursor-pointer items-center gap-2.5 rounded-[12px] sm:hidden"
          :class="{ 'brand-halo-open': showAssistant }"
          title="AI 助手"
          aria-label="AI 助手"
          @click="showAssistant = true"
        >
          <!--
            品牌图标 = **AI 助手**（2026-10-29 用户两次口径的最终版）。

            第一次用户说「把左上角的 logo 改为 ai 图标呼吸动画（可以采用 ai 弹窗里的图标）」，
            我照字面做成了弹窗标题栏那颗 conic 炫彩光球 + 外圈光晕 —— 用户反馈「太杂乱了，
            就简单图标加一点动效就好」。所以现在**不做彩色球、不做光晕环**：
              · 图标：白底黑图标（2026-10-29 用户口径：缩小 + 黑白，副星闪烁、主星不动）。
                品牌色已并入主题系统（四套强调色），图标本身不染色，避免主题一换就变味；
              · 动效：只给图标一层很轻的明暗呼吸（brightness + opacity，3.6s），
                没有缩放、没有扩散圈、没有彩色流光 —— 看得出「活着」，但不会抢注意力。
            暂停条件见 style.css 的 .brand-ai-icon 那段（弹窗开着 / 页面不可见 / 减弱动效）。
          -->
          <!-- 2026-10-29 口径：缩小 + 黑白配色（白底黑图标），副星闪烁、主星不动。 -->
          <span class="relative grid h-8 w-8 shrink-0 place-items-center rounded-[8px] border border-[var(--ys-border)] bg-white text-[var(--ys-text)] shadow-[0_1px_2px_rgba(0,0,0,0.06)] transition-[filter,transform] duration-200 group-hover:brightness-[0.97]">
            <span class="ys-ai-stars relative grid place-items-center" aria-hidden="true">
              <Sparkles class="ys-ai-star-main h-[15px] w-[15px]" :stroke-width="2" />
              <Sparkles class="ys-ai-star-sub absolute h-[6px] w-[6px]" :stroke-width="2.4" />
            </span>
          </span>
          <span class="hidden text-left leading-tight sm:block">
            <b class="block text-[15px] font-semibold tracking-[-0.01em] text-[var(--ys-text)]">曲率</b>
            <small class="block text-[10px] font-medium tracking-[0.02em] text-[var(--ys-text-aux)]">AI Music Hub</small>
          </span>
        </button>

        <!--
          当前页面名只在**手机**上出现（用户 2026-10-23：「帮我去掉桌面端，当前用户选择的
          导航页面名字会显示在左上角的 logo 右边」）。

          为什么桌面端可以去：左侧栏的导航项本身已经高亮了当前页（那就是「我在哪」的答案），
          顶部再写一遍是同一件事说两遍；腾出来的位置让音源胶囊更靠左，头部更干净。

          为什么手机端必须留：手机上侧栏是抽屉，关着的时候界面上**没有**任何地方标示
          当前在哪一页，删了就成了「不知道自己在哪」。分隔线跟着一起 `sm:hidden`，
          否则桌面端会在 logo 后面留一根孤零零的竖线。
        -->
        <span class="hidden h-5 w-px shrink-0 bg-[var(--ys-border)] sm:hidden" aria-hidden="true"></span>
        <h1
          class="min-w-0 truncate text-[15px] font-semibold tracking-[-0.01em] text-[var(--ys-text)] sm:hidden"
          :title="currentViewDesc"
        >
          {{ currentViewName }}
        </h1>

        <div class="ml-auto flex shrink-0 items-center gap-1.5">
          <!-- 当前音源状态胶囊：中性底 + 一颗状态点。
               原来是绿底绿字的药丸 —— 满屏绿色是因为这类「装饰性强调」太多，
               强调色应该留给「正在发生的事」，而不是每个常驻控件。 -->
          <button
            @click="navigateTo('sources')"
            class="flex min-w-0 max-w-[92px] items-center gap-1.5 rounded-full border border-[var(--ys-border)] bg-white/70 px-2 py-1.5 text-[var(--ys-text-muted)] transition-colors hover:bg-white hover:text-[var(--ys-text)] sm:hidden"
            :title="`当前音源：${activeSourceMeta?.name || '未设置'} —— 点开管理音源`"
            :aria-label="`当前音源：${activeSourceMeta?.name || '未设置'}，打开音源管理`"
          >
            <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="activeSourceMeta ? 'bg-[var(--ys-ok)]' : 'bg-[var(--ys-warn)]'"></span>
            <span class="truncate text-[11px] font-medium sm:hidden">{{ shortSourceName }}</span>
            <span class="hidden truncate text-[11px] font-medium sm:inline">{{ activeSourceMeta?.name || '音源' }}</span>
          </button>
          <!--
            AI 助手入口只剩**左上角那颗 AI 光球**（2026-10-29 用户：「右上角的 ai 图标去掉」）。
            原来这里还有一颗 Sparkles 小方按钮，和品牌按钮是同一个入口 —— 同一件事摆两处，
            只是让头部更挤。删掉后手机端也没有损失：品牌按钮在手机上照常可见可点。
          -->
          <!-- 播放器入口在桌面侧栏底部，手机没有侧栏，所以只有手机在这儿放一个图标入口 -->
          <button
            v-if="currentSong"
            @click="showImmersive = true"
            class="shrink-0 rounded-[8px] border border-[var(--ys-border)] bg-white/70 p-2 text-[var(--ys-text-muted)] transition-colors hover:bg-white hover:text-[var(--ys-text)] sm:hidden"
            title="打开播放器"
            aria-label="打开播放器"
          >
            <Disc class="h-4 w-4" />
          </button>
        </div>
      </div>
    </header>

    <!-- 顶栏之下 = 一行两列：桌面左侧栏 + 内容列。
         内层用 `<div class="flex min-h-0 flex-1">` 包住这两个兄弟节点（原来是根容器的直接子节点）；
         为了不制造 250 行纯缩进 diff，里面的缩进没有跟着加一级。 -->
    <div class="flex min-h-0 flex-1">

    <!-- ════════════ 桌面左侧栏（sm+ 才出现；手机用底部标签栏） ════════════
         2026-10-29 用户：「将ai图标和右边的音源按钮调整到左侧边栏.放在侧栏底部.
         看我给你的图片.加入版本号和项目地址(模仿图片).增加侧栏收缩功能.」
         → 顶栏的 AI 图标与音源胶囊搬进侧栏底部（顶栏只留手机端那份）；
           侧栏底部新增：AI 图标、音源胶囊、版本号 + 项目地址、收缩按钮。
           收缩后宽度 216px → 56px，导航只留图标。 -->
    <aside
      class="z-20 hidden shrink-0 flex-col bg-[var(--ys-chrome)] sm:flex transition-[width] duration-200 ease-out"
      :class="[sidebarCollapsed ? 'w-[56px] sb-collapsed' : 'w-[216px]']"
    >
      <!--
        品牌 + 开放接口入口都搬到**顶部一条栏**了（2026-10-18 用户口径：「把页面名移到
        logo 和音源那行去」）——侧栏不再有品牌行，从导航直接开始，省下 68px。
      -->

      <!-- 分组导航：听（发现/曲库）· 管（整理/订阅/下载）· 配置（音源/账号/系统）。
           分组只影响呈现（navViews.js 的 group 字段），id 与深链不变。
           ⚠️ 分组标题不再用「10px 加粗 + 0.14em 字距」的英文小标题写法：
           中文这么排会碎成一条虚线，改成 11px 常规灰即可。 -->
      <nav class="no-scrollbar min-h-0 flex-1 space-y-5 overflow-y-auto px-2 py-4" aria-label="主导航">
        <div v-for="g in navGroups" :key="g.id"
          :class="groupTitleHidden(g) ? '-mx-2 border-t border-[var(--ys-border)] px-2 pt-4' : ''">
          <!-- 分组标题与组内唯一条目同名时（「控制台」组只有「控制台」一页）不重复印两遍，
               用一条细分割线代替标题，读起来是「另一个分区」而不是「目录里的目录」。 -->
          <div v-if="!groupTitleHidden(g)" class="sb-collapse"><p class="sb-collapse-inner mb-1.5 px-2.5 text-[11px] font-medium text-[var(--ys-text-aux)]">{{ g.name }}</p></div>
          <div class="space-y-0.5">
            <button
              v-for="item in g.items"
              :key="item.id"
              @click="goView(item.id)"
              :title="item.id === 'push' && pushBadge.show ? `${item.name} —— ${pushBadge.title}` : item.name"
              :aria-label="item.id === 'push' && pushBadge.show ? `${item.name} —— ${pushBadge.title}` : item.name"
              :aria-current="currentView === item.id ? 'page' : undefined"
              :class="[
                'relative flex w-full items-center rounded-[var(--ys-radius-control)] px-2.5 py-[7px] text-[13px] font-medium transition-colors duration-[var(--ys-dur-1)]',
                sidebarCollapsed ? 'justify-center' : 'gap-2.5',
                /* 飞牛口径：选中 = 白底 + 1px 结构线压在 F3F3F3 框架层上（**不是彩色底**，
                   也不是靠阴影浮起）。这是它侧栏最标志性的一笔，别改成 bg-emerald-50。 */
                currentView === item.id
                  ? 'bg-white text-[var(--ys-text)] shadow-[0_1px_2px_rgba(0,0,0,0.06)]'
                  : 'text-[var(--ys-text-secondary)] hover:bg-[var(--ys-surface-hover)] hover:text-[var(--ys-text)]'
              ]"
            >
              <component
                :is="item.icon"
                class="h-4 w-4 shrink-0"
                :class="currentView === item.id ? 'text-[var(--ys-accent)]' : 'text-[var(--ys-text-aux)]'"
                :stroke-width="1.8"
              />
              <!-- 有订阅任务时，导航项文字换成问题精简文案（1 个任务）或「任务进行ing」（多个），
                   见 services/sidebarBadges.js；没任务时照常写「订阅更新」。 -->
              <span class="sb-label truncate">{{ navLabelWithBadge(item.id, item.name, pushBadge) }}</span>
              <!-- 下载进行中的数量角标（跟着任务走，队列空了自动消失） -->
              <span
                v-if="item.id === 'download' && downloadManager.activeCount.value > 0"
                class="sb-badge ml-auto grid shrink-0 place-items-center rounded-full bg-[var(--ys-accent)] px-1.5 py-px text-[10px] font-semibold text-white"
              >{{ downloadManager.activeCount.value }}</span>
              <!-- 订阅总数角标（静态计数，灰色不抢眼） -->
              <span
                v-else-if="item.id === 'push' && pushEngine.pushTotalCount.value > 0"
                class="sb-badge ml-auto shrink-0 rounded-full bg-[var(--ys-surface-control)] px-1.5 py-px text-[10px] font-medium text-[var(--ys-text-secondary)]"
              >{{ pushEngine.pushTotalCount.value }}</span>
            </button>
          </div>
        </div>
      </nav>

      <!-- 侧栏底部：只留两颗图标按钮 —— 项目图标（AI 助手）+ 音源。
           2026-10-29 用户：「只保留ai图标和音源图标,不需要曲率文字和音源文字,就用音源首字代表就可以了.
           ai图标缩小,采用黑白配色.白底黑图标,呼吸灯改为图标的副星星闪烁,主星星不变.」
           → 去掉品牌文字与音源名；AI 图标改为白底黑星，一颗大星（主，静止）+ 一颗小星（副，闪烁）；
             音源用首字代表（如「极」）。
           其余（版本号 / GitHub / 更新 / 播放器 / 收缩）保留，折叠时收高淡出。 -->
      <div class="shrink-0 border-t border-[var(--ys-border)] p-2.5" :class="sidebarCollapsed ? 'space-y-1.5' : 'space-y-2'">
        <!--
          底部图标行（2026-11-25 用户口径）：
            「「发现新版本」卡片：浓缩为一个图标，和 AI 图标、音源图标排在同一行。」
            「任务状态也改为图标，放在同一行。」
            「侧栏的收缩图标与其他图标位置不对齐，请修正。」
          → 所以这一行是**统一规格**的一排按钮：36×36 圆角方块，内容居中；
            更新 = 箭头图标（角点小圆点表示有新版本/已装好）；
            待处理 = 收件箱图标（角标数字为待处理条数），点开在图标上方弹出明细；
            折叠按钮也进来当同规格的一颗 —— 之前它是整宽按钮，图标中心与上面那排
            对不齐（用户看出来的就是这一处）。
            侧栏收缩到 56px 时，flex-wrap 会让它们自然竖成一列，不再单独写 flex-col 分支。
        -->
        <!--
          设置入口（2026-11-25 用户最终口径，改自 magpie 的 #prefs）：
            侧栏最下面的「设置」——**样式与其他导航项完全一致**（选中态也是白底 + 结构线 + 图标转主题色，
            不是另画一颗 bordered pill）；点它展开分类列表，列表是普通块级元素、撑开侧栏参与布局。
            用户原话：「侧边栏的系统导航可以去掉了.设置的样式依旧保持其他侧边栏的样式,选中状态框和颜色.
            并且我觉得这个不应该是个顶上加一个弹出框,而是一个展开框,点击其他区域不会自动收缩。」
            选分类 = 落到 system/settings 那一段，页面只渲染该类的设置块
            （分类清单与「当前分类」在 services/settingsGroup.js）。
            「日志」也在这里 —— 用户：「日志就加在设置里好了」，
            它走 navigateTo('logs')，仍然是 system 页的另一段，通知里的「查看日志」不受影响。
        -->
        <div class="space-y-0.5">
          <!--
            分类列表是**普通块级元素**（不是 absolute 浮层）：展开时撑开侧栏、参与布局，
            「设置」按钮因此会被顶上去 —— 用户 2026-11-25 明确接受这一点：
              「我觉得这个不应该是个顶上加一个弹出框,而是一个展开框,点击其他区域不会自动收缩。」
            所以这里没有 outside-click 收起，只有再点一次「设置」才收。
          -->
          <div v-if="settingsOpen && !sidebarCollapsed" id="settings-cats" role="menu" aria-label="设置分类">
            <button
              v-for="g in SETTINGS_GROUPS"
              :key="g.id"
              type="button"
              role="menuitem"
              class="relative flex w-full items-center gap-2.5 rounded-[var(--ys-radius-control)] px-2.5 py-[7px] text-left text-[13px] font-medium transition-colors duration-[var(--ys-dur-1)]"
              :class="settingsGroupOn(g.id)
                ? 'bg-white text-[var(--ys-text)] shadow-[0_1px_2px_rgba(0,0,0,0.06)]'
                : 'text-[var(--ys-text-secondary)] hover:bg-[var(--ys-surface-hover)] hover:text-[var(--ys-text)]'"
              :aria-current="settingsGroupOn(g.id) ? 'true' : undefined"
              @click="openSettingsGroup(g.id)"
            >
              <component
                :is="SETTINGS_ICONS[g.id]"
                class="h-4 w-4 shrink-0"
                :class="settingsGroupOn(g.id) ? 'text-[var(--ys-accent)]' : 'text-[var(--ys-text-aux)]'"
                :stroke-width="1.8"
              />
              <span class="truncate">{{ g.name }}</span>
            </button>
          </div>
          <!-- 设置本身也是一颗标准导航项（同样的 13px/圆角/白底选中态），不是另一套 pill。 -->
          <button
            type="button"
            class="relative flex w-full items-center rounded-[var(--ys-radius-control)] px-2.5 py-[7px] text-[13px] font-medium transition-colors duration-[var(--ys-dur-1)]"
            :class="[
              sidebarCollapsed ? 'justify-center' : 'gap-2.5',
              settingsActive
                ? 'bg-white text-[var(--ys-text)] shadow-[0_1px_2px_rgba(0,0,0,0.06)]'
                : 'text-[var(--ys-text-secondary)] hover:bg-[var(--ys-surface-hover)] hover:text-[var(--ys-text)]'
            ]"
            data-settings-toggle
            :aria-expanded="settingsOpen ? 'true' : 'false'"
            aria-controls="settings-cats"
            title="设置"
            @click="toggleSettings"
          >
            <Settings
              class="h-4 w-4 shrink-0"
              :class="settingsActive ? 'text-[var(--ys-accent)]' : 'text-[var(--ys-text-aux)]'"
              :stroke-width="1.8"
            />
            <span class="sb-label flex-1 truncate text-left">设置</span>
            <ChevronUp
              v-if="!sidebarCollapsed"
              class="sb-label h-3.5 w-3.5 shrink-0 text-[var(--ys-text-aux)] transition-transform duration-200"
              :class="settingsOpen ? 'rotate-180' : ''"
              :stroke-width="2"
            />
          </button>
        </div>

        <div ref="statusRowRef" class="relative flex flex-wrap items-center justify-center gap-2">
          <!--
            待处理弹层：贴在图标行上方。内容与原来侧栏底部那份「任务状态」列表完全同源
            （statusItems，口径在 services/libraryView.js，有单测），只是从常驻改成按需展开。
          -->
          <div
            v-if="showStatusPop && statusItems.length"
            class="absolute bottom-full left-1/2 z-30 mb-2 w-[216px] -translate-x-1/2 overflow-hidden rounded-[12px] border border-[var(--ys-border)] bg-white shadow-[0_10px_28px_rgba(0,0,0,0.14)]"
            role="dialog"
            aria-label="待处理"
          >
            <p class="border-b border-[var(--ys-border)] px-2.5 py-1.5 text-[11px] font-medium text-[var(--ys-text-aux)]">待处理</p>
            <button
              v-for="s in statusItems" :key="s.id"
              @click="s.go(); showStatusPop = false"
              class="flex w-full items-center gap-2 px-2.5 py-1.5 text-left text-[12px] transition-colors hover:bg-[var(--ys-surface-hover)]"
              :title="s.label"
            >
              <component :is="s.icon" class="h-3.5 w-3.5 shrink-0" :class="s.iconClass" :stroke-width="1.8" />
              <span class="min-w-0 flex-1 truncate text-[var(--ys-text-secondary)]">{{ s.label }}</span>
              <span class="shrink-0 rounded-full px-1.5 py-0.5 text-[10px] font-medium" :class="s.badgeClass">{{ s.count }}</span>
            </button>
          </div>

          <!-- 项目图标（AI 助手）：白底 + 黑星主星 + 黑星副星闪烁 -->
          <button
            @click="showAssistant = true"
            class="brand-halo brand-halo--ai group flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-[12px] border border-[var(--ys-border)] bg-white text-[var(--ys-text)] shadow-[0_1px_2px_rgba(0,0,0,0.06)] transition-[filter,transform] duration-200 hover:brightness-[0.97]"
            :class="{ 'brand-halo-open': showAssistant }"
            title="AI 助手"
            aria-label="AI 助手"
          >
            <span class="ys-ai-stars relative grid place-items-center" aria-hidden="true">
              <Sparkles class="ys-ai-star-main h-[17px] w-[17px]" :stroke-width="2" />
              <Sparkles class="ys-ai-star-sub absolute h-[7px] w-[7px]" :stroke-width="2.4" />
            </span>
          </button>

          <!-- 音源：用音源首字代表 -->
          <button
            @click="navigateTo('sources')"
            class="group relative grid h-9 w-9 shrink-0 cursor-pointer place-items-center rounded-[12px] border border-[var(--ys-border)] bg-white/80 text-[13px] font-semibold text-[var(--ys-text-muted)] transition-colors hover:bg-white hover:text-[var(--ys-text)]"
            :title="`当前音源：${activeSourceMeta?.name || '未设置'} —— 点开管理音源`"
            :aria-label="`当前音源：${activeSourceMeta?.name || '未设置'}，打开音源管理`"
          >
            <span class="leading-none">{{ sourceInitial }}</span>
            <span class="absolute -top-0.5 -right-0.5 h-2 w-2 rounded-full ring-2 ring-[var(--ys-chrome)]" :class="activeSourceMeta ? 'bg-[var(--ys-ok)]' : 'bg-[var(--ys-warn)]'"></span>
          </button>

          <!-- 新版本：一颗图标（只在检测到更新 / 更新在跑时出现） -->
          <button
            v-if="updateEntry"
            @click="showUpdateModal = true"
            class="relative grid h-9 w-9 shrink-0 cursor-pointer place-items-center rounded-[12px] border bg-white transition-colors hover:bg-[var(--ys-surface-hover)]"
            :class="updateEntry.tone === 'done'
              ? 'border-[var(--ys-accent)]/40 text-[var(--ys-accent)]'
              : 'border-[var(--ys-border)] text-[var(--ys-text-muted)] hover:text-[var(--ys-text)]'"
            :title="updateEntry.label"
            :aria-label="updateEntry.label"
          >
            <ArrowUpCircle class="h-[17px] w-[17px]" :class="{ 'animate-pulse': updateEntry.tone === 'new' }" :stroke-width="1.8" />
            <span
              class="absolute -top-0.5 -right-0.5 h-2 w-2 rounded-full ring-2 ring-[var(--ys-chrome)]"
              :class="updateEntry.tone === 'done' ? 'bg-[var(--ys-ok)]' : 'bg-[var(--ys-accent)]'"
            ></span>
          </button>

          <!-- 待处理：一颗图标 + 条数角标，点开上方弹层 -->
          <button
            v-if="statusItems.length"
            @click="showStatusPop = !showStatusPop"
            class="relative grid h-9 w-9 shrink-0 cursor-pointer place-items-center rounded-[12px] border bg-white transition-colors hover:bg-[var(--ys-surface-hover)]"
            :class="showStatusPop
              ? 'border-[var(--ys-accent)]/40 bg-[var(--ys-accent-soft)] text-[var(--ys-accent)]'
              : 'border-[var(--ys-border)] text-[var(--ys-text-muted)] hover:text-[var(--ys-text)]'"
            :title="`待处理 ${statusPendingCount} 项`"
            :aria-label="`待处理 ${statusPendingCount} 项，点开查看`"
            :aria-expanded="showStatusPop ? 'true' : 'false'"
          >
            <Inbox class="h-[17px] w-[17px]" :stroke-width="1.8" />
            <span class="absolute -top-1 -right-1 grid min-w-[15px] place-items-center rounded-full bg-[var(--ys-accent)] px-1 text-[9.5px] font-semibold leading-[15px] text-white">{{ statusPendingCount > 99 ? '99+' : statusPendingCount }}</span>
          </button>

          <!-- 折叠：同规格的一颗（原来整宽，导致图标中心与上面那排错位） -->
          <button
            @click="toggleSidebar"
            class="grid h-9 w-9 shrink-0 cursor-pointer place-items-center rounded-[12px] text-[var(--ys-text-aux)] transition-colors hover:bg-[var(--ys-surface-hover)] hover:text-[var(--ys-text)]"
            :title="sidebarCollapsed ? '展开侧栏' : '收缩侧栏'"
            :aria-label="sidebarCollapsed ? '展开侧栏' : '收缩侧栏'"
          >
            <component :is="sidebarCollapsed ? PanelLeftOpen : PanelLeftClose" class="h-[17px] w-[17px]" :stroke-width="1.8" />
          </button>
        </div>

        <!-- 版本号 + 项目地址（2026-10-29 用户：「项目地址的图标替换到互联网图标,并且版本号也可以跳转」）
             → 图标由 Github 换成互联网（Globe）；版本号整行变成链接，和图标一起指向同一个仓库地址。
             图标已在链接里，所以版本号前不再单独放一颗地球。 -->
        <div class="flex items-center justify-center">
          <a
            :href="PROJECT_URL"
            target="_blank"
            rel="noopener noreferrer"
            class="group inline-flex shrink-0 items-center justify-center text-orange-500 transition-colors hover:text-orange-600 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-orange-400"
            :class="sidebarCollapsed
              ? 'h-8 w-8 rounded-[var(--ys-radius-control)] border border-[var(--ys-line-control)] bg-white hover:bg-[var(--ys-surface-hover)]'
              : 'min-w-0 rounded-[8px] px-1 py-0.5 pr-1.5 hover:bg-[var(--ys-surface-hover)]'"
            :title="`v${appVersion} · 打开项目主页（${PROJECT_URL_LABEL}）`"
            :aria-label="`版本 v${appVersion}，点击打开项目主页`"
          >
            <Globe class="h-3.5 w-3.5 shrink-0 text-orange-400 transition-transform duration-200 group-hover:rotate-[18deg]" :class="sidebarCollapsed ? '' : 'mr-0.5'" :stroke-width="1.8" />
            <span class="sb-label truncate text-[11px] font-medium leading-none">v{{ appVersion }}</span>
          </a>
        </div>
      </div>
    </aside>

    <!-- ════════════ 内容列（主内容；品牌 + 页面名 + 音源已提到最上面那条栏） ════════════
         2026-10-30 用户口径：「飞牛原本 ui 中，导航中的页面的整个最外层的大卡片是有弧度的」——
         飞牛的做法是：**画布灰、内容区是一整块白卡**，白卡有弧度（12px 左右），
         卡片四周露出一点灰底，卡片与灰底之间那圈留白就是弧度看得见的地方。
         所以这里把「内容列」整体变成那张大卡片：
           · 桌面（sm+）：内容列四周留 8px 灰底，白卡 rounded-[var(--ys-radius-block)]，
             上下左右各留 8px，卡片本身 overflow-hidden（内部圆角被裁在弧度里）。
           · 手机：屏幕窄，留白会挤掉内容宽度 → 保持贴边、无弧度（飞牛手机端同样是满屏）。
         注意 PlayerBar 是 fixed 定位，不受这张卡的裁剪影响。 -->
    <div class="ys-content-card relative flex min-w-0 flex-1 flex-col">

      <!--
        飞牛「文件访问授权」引导条（2026-10-31 用户要求：「用户没有设置，在应用页面也要有提示」）。

        为什么放在这里，而不是塞进某个具体页面：授权是**全应用级**的前置条件 ——
        没授权时曲库、播放、下载、整理全都不正常，提示只挂在「本地曲库」页的话，
        用户从首页进来就永远看不到它。挂在内容区最上方，切哪一页都看得见。
        组件自己判断要不要显示（不在飞牛环境 / 已授权 → 整条不渲染，不占位）。
      -->
      <div class="px-3 pt-2 sm:px-4">
        <FnosAuthNotice @granted="onFnosGranted" />
      </div>

      <!-- Main Content -->
      <!-- 主内容区：左右滑动切页（跟手位移 / 到头阻尼 / 速度判定，见 components/SwipePager.vue） -->
      <SwipePager
        :order="swipeOrderList"
        :current="currentView"
        :segment="segmentOf(currentView)"
        :inner-segs="innerSegsMap"
        :last-segments="segState"
        @update:current="v => goView(v)"
        @update:segment="v => setSegment(currentView, v)"
      >
        <!--
          发现音乐（发现 / 榜单）—— 2026-10-15 重构把「榜单管理」从顶层页降为**页内第二段**。
          理由：它和「发现」都是浏览内容，平级排在导航里只会让导航越来越长（用户反馈过「挤」）；
          而整页替换又会丢掉另一段的滚动位置与已加载数据（切回来要重新等）。
          所以两段都常驻、v-show 切换 —— 与 SwipePager 对页面的策略一致。
        -->
        <!--
          发现音乐（发现 / 榜单）—— 两段都是**浏览**，所以由同一个组件渲染：
          榜单段的卡片网格与发现段的排行榜单网格本来就是同一份数据、同一个卡片 UI，
          各自实现一遍就是「同一件事写两遍」（用户 2026-10-18：「逻辑不要重复」）。
          SearchView 收 `segment` prop 自己决定渲染哪一段；榜榜单的注入设置是
          它内部一个可折叠面板，不再是独立的一页。
        -->
        <!--
          ═══ 分段页的三个槽位（2026-10-29 第五次改版：小导航固定，只滑内容）═══════════

          用户口径：「页内小导航组件应该固定吧，不跟随滑动，只有导航栏下面的页面滑动。
          除了大导航页之间切换，小导航组件跟随大页面滑动」。

          所以每个分段页正好写三样东西：
            · `#page-head-<页>`  —— 分段器。钉死在内层滑轨**外面**，页内换段时一动不动；
            · `#inner-<页>-<段>` —— 只放内容。站在内层滑轨上，页内换段时只有它滑；
            · 大导航之间换页时，上面两块都在同一个 `<section>` 里，被外层轨道整块推走 ——
              那正是「小导航跟随大页面滑动」的那半句。
          ⚠️ 不要再写 `#view-<页>` 外壳：SwipePager 判定这一页有内层滑轨后只渲染 inner 分支。
          ⚠️ 也不要像上一版那样把分段器复制到每一格里：页内换段时它会跟着飞走。
        -->

        <!-- 发现音乐（发现 / 榜单）：两段都是**浏览**，由同一个 SearchView 渲染
             （收 `segment` prop 自己决定渲哪一段，见 2026-10-18 的说明）。 -->
        <template #page-head-search>
          <div class="bg-white px-4 pt-3 pb-1">
            <SegmentedControl
              :segments="decoratedSegments('search')"
              :model-value="segmentOf('search')"
              @update:model-value="v => setSegment('search', v)"
            />
          </div>
        </template>
        <template #inner-search-discover>
          <div class="grid h-full grid-cols-1">
            <SearchView
              v-if="segMounted('search', 'discover')"
              segment="discover"
              :active-source="activeSourceMeta"
              :active-source-ids="activeSourceIds"
              :play-mode="playMode"
              :current-song="currentSong"
              :is-playing="isPlaying"
              :lyric-data="lyricData"
              :trans-data="transData"
              :current-time="currentTime"
              :duration="duration"
              @update:play-mode="val => playMode = val"
              @play="playSong"
              @play-all="playAllSongs"
              @navigate="view => goView(view)"
              @prev="playPrev"
              @next="playNext"
              @toggle-play="togglePlay"
              @seek="onSeek"
              :bar-query="barSearchQuery"
              :bar-search-nonce="barSearchNonce"
            />
          </div>
        </template>
        <template #inner-search-charts>
          <div class="grid h-full grid-cols-1">
            <SearchView
              v-if="segMounted('search', 'charts')"
              segment="charts"
              :active-source="activeSourceMeta"
              :active-source-ids="activeSourceIds"
              :play-mode="playMode"
              :current-song="currentSong"
              :is-playing="isPlaying"
              :lyric-data="lyricData"
              :trans-data="transData"
              :current-time="currentTime"
              :duration="duration"
              @update:play-mode="val => playMode = val"
              @play="playSong"
              @play-all="playAllSongs"
              @navigate="view => goView(view)"
              @prev="playPrev"
              @next="playNext"
              @toggle-play="togglePlay"
              @seek="onSeek"
              :bar-query="barSearchQuery"
              :bar-search-nonce="barSearchNonce"
            />
          </div>
        </template>

        <template #view-library>
          <LibraryManager class="h-full" @play="playSong" />
        </template>

        <!-- 补全整理（补全 / 修复 / 音质 / 快照）：TidyView 只挂载一次、各段 v-show 常驻，
             段间状态不丢（跑完的体检结果切走再切回来还在）。音质段的内容是 QualityView。 -->
        <template #page-head-tidy>
          <div class="bg-white px-4 pt-3 pb-1">
            <SegmentedControl
              :segments="decoratedSegments('tidy')"
              :model-value="segmentOf('tidy')"
              @update:model-value="v => setSegment('tidy', v)"
            >
              <template #trail>
                <TidyDirChip />
              </template>
            </SegmentedControl>
          </div>
        </template>
        <template #inner-tidy-complete>
          <TidyView class="h-full" segment="complete" />
        </template>
        <template #inner-tidy-repair>
          <TidyView class="h-full" segment="repair" />
        </template>
        <template #inner-tidy-quality>
          <div class="grid h-full grid-cols-1">
            <QualityView
              v-if="segMounted('tidy', 'quality')"
              v-show="segmentOf('tidy') === 'quality'"
            />
          </div>
        </template>
        <template #inner-tidy-organize>
          <div class="grid h-full grid-cols-1">
            <OrganizeView
              v-if="segMounted('tidy', 'organize')"
              v-show="segmentOf('tidy') === 'organize'"
              @play="playSong"
            />
          </div>
        </template>
        <template #inner-tidy-records>
          <TidyView class="h-full" segment="records" />
        </template>

        <template #view-push>
          <PushManager class="h-full" />
        </template>

        <!-- 下载（队列 / 歌单导入 / 自动记录）：DownloadHub 读 navBus 的当前分段 -->
        <template #page-head-download>
          <div class="bg-white px-4 pt-3 pb-1">
            <SegmentedControl
              :segments="decoratedSegments('download')"
              :model-value="segmentOf('download')"
              @update:model-value="v => setSegment('download', v)"
            />
          </div>
        </template>
        <template #inner-download-queue>
          <DownloadHub class="h-full" :active-source="activeSourceMeta" segment="queue" />
        </template>
        <template #inner-download-playlist>
          <DownloadHub class="h-full" :active-source="activeSourceMeta" segment="playlist" />
        </template>
        <template #inner-download-autodl>
          <DownloadHub class="h-full" :active-source="activeSourceMeta" segment="autodl" />
        </template>

        <template #view-activity><ActivityView /></template>
        <template #view-sources>
          <SourceManager
            @source-changed="onSourceChanged"
            @pool-changed="onPoolChanged"
            @open-disclaimer="openDisclaimer(false)"
          />
        </template>
        <template #view-accounts><AccountManager /></template>
        <!-- 系统（设置 / 日志）：都是「工具/配置」页，出问题时来看，改完就走。
             日志里看到失败 → 去设置改参数，所以并成一页的两段。 -->
        <!-- 2026-11-25：系统页不再挂「设置 / 日志」分段器 —— 切换入口统一到侧栏左下角
             那颗「设置」按钮弹出的分类框（用户：「日志就加在设置里好了」）。
             navigateTo('logs') 仍然有效（通知里的「查看日志」照旧落到日志那一段）。 -->
        <template #page-head-system>
          <div class="bg-white" />
        </template>
        <!--
          ⚠️ 2026-10-29：每格只放**自己那一段**的组件。
          之前两格是把「设置 + 日志」原封不动各贴一份（靠 v-show 互斥隐藏），
          结果同一个 AppSettings 挂了两份实例：它内部拉状态、订阅事件的副作用被跑两遍，
          用户在上面填的东西也可能被另一份的刷新覆盖 —— 滑轨一页一格的写法下，
          组件实例就该跟格子一一对应。
        -->
        <template #inner-system-settings>
          <div class="grid h-full grid-cols-1">
            <AppSettings
              v-if="segMounted('system', 'settings')"
              v-show="segmentOf('system') === 'settings'"
              @open-disclaimer="openDisclaimer(false)"
            />
          </div>
        </template>
        <template #inner-system-logs>
          <div class="grid h-full grid-cols-1">
            <LogViewer v-if="segMounted('system', 'logs')" v-show="segmentOf('system') === 'logs'" />
          </div>
        </template>

      </SwipePager>
    </div>

    </div><!-- /侧栏 + 内容列 -->

    <!-- ════════════ 手机底部「灵动岛」（.mobile-dock：只在触屏 + 窄屏出现，见 style.css） ════════════
         2026-10-18 用户口径：「底部导航重构 ui，整体采用底部搜索框样式并融合…… 2:1 的方式展示
         导航和搜索框（中间要间隙，左边是椭圆，右边是个搜索圆。点击搜索圆，融合两个圆并出现
         搜索框）有点像苹果灵动岛」。

         结构 = 左椭圆（导航：4 个高频视图 + 更多） + 间隙 + 右圆（搜索），宽度 2:1。
         点右圆 → `islandOpen`：间隙收到 0、两个形状贴合成**一条胶囊**（边框各留半边，
         接缝处不画线），左边内容从「图标排」换成「输入框」。再点一次 / 点外面 / Esc 收回。

         总高仍是 --dock-h（56px + 底部安全区）：PlayerBar / FeedbackHost / 页面底部留白
         的避让量一个像素都不用改。 -->
    <nav class="mobile-dock fixed inset-x-0 bottom-0 z-30 pb-[var(--safe-bottom)]" aria-label="主导航">
      <div
        class="mx-3 mt-1 flex h-14 items-stretch transition-[gap] duration-300 ease-out motion-reduce:duration-0"
        :class="islandOpen ? 'island-merged gap-0' : 'gap-2'"
      >
        <!-- 左椭圆：导航（灵动岛打开时它变成搜索输入框） -->
        <div
          class="relative min-w-0 flex-1 overflow-hidden rounded-full border bg-white/90 shadow-[0_8px_30px_rgba(0,0,0,0.10)] backdrop-blur-xl transition-[border-radius] duration-300 ease-out motion-reduce:duration-0"
          :class="islandOpen ? 'rounded-r-none border-r-0 border-[var(--ys-border)]' : 'border-[var(--ys-border)]'"
        >
          <!-- 闭：导航图标排 -->
          <div
            v-if="!islandOpen"
            class="flex h-full items-stretch transition-opacity duration-200"
          >
            <button
              v-for="item in mobileTabs"
              :key="item.id"
              @click="goView(item.id)"
              :title="item.name"
              :aria-label="item.name"
              :aria-current="currentView === item.id ? 'page' : undefined"
              :class="[
                'relative flex flex-1 flex-col items-center justify-center gap-0.5 text-[10px] font-medium transition-colors',
                currentView === item.id ? 'text-[var(--ys-accent)]' : 'text-[var(--ys-text-aux)]'
              ]"
            >
              <component :is="item.icon" class="h-[18px] w-[18px]" />
              <!-- 停在有分段的页上时，标签跟着当前段走（「发现」页里切到榜单段就写「榜单」）
                   —— 手机上分段器在页面顶部，标签栏是最低成本的「我在哪」提示 -->
              <span>{{ mobileTabLabel(item) }}</span>
            </button>
            <button
              @click="showMoreDrawer = true"
              title="更多"
              aria-label="更多（下载 / 控制台 / 音源 / 账号 / 系统）"
              :aria-expanded="showMoreDrawer"
              :class="[
                'relative flex flex-1 flex-col items-center justify-center gap-0.5 text-[10px] font-medium transition-colors',
                showMoreDrawer ? 'text-[var(--ys-accent)]' : 'text-[var(--ys-text-aux)]'
              ]"
            >
              <MoreHorizontal class="h-[18px] w-[18px]" />
              <span>更多</span>
              <!-- 下载现在住在抽屉里：进行中的数量就挂在这个入口上 -->
              <span
                v-if="downloadManager.activeCount.value > 0"
                class="absolute right-[22%] top-1 min-w-[15px] rounded-full bg-[var(--ys-accent)] px-1 text-center text-[9px] font-bold leading-[15px] text-white"
              >{{ downloadManager.activeCount.value }}</span>
              <!-- 否则有「需要你处理」的事项时给个红点（抽屉里才是完整列表） -->
              <span
                v-else-if="statusItems.some((s) => s.tone === 'error' || s.tone === 'warn')"
                class="absolute right-[24%] top-2 h-1.5 w-1.5 rounded-full bg-[var(--ys-danger)]"
              ></span>
            </button>
          </div>

          <!-- 开：搜索输入框（融合后左侧这一半） -->
          <form
            v-else
            class="flex h-full items-center gap-2 px-3.5"
            @submit.prevent="submitIslandSearch"
          >
            <Search class="h-4 w-4 shrink-0 text-[var(--ys-accent)]" />
            <input
              ref="islandInput"
              v-model="islandQuery"
              type="search"
              enterkeyhint="search"
              placeholder="搜索歌曲、歌手、专辑…"
              aria-label="搜索歌曲、歌手、专辑"
              class="min-w-0 flex-1 bg-transparent text-[13px] text-[var(--ys-text)] outline-none placeholder:text-[var(--ys-text-aux)]"
              @keydown.esc="closeIsland"
            />
            <button
              v-if="islandQuery"
              type="button"
              class="shrink-0 rounded-full p-1 text-[var(--ys-text-aux)] transition-colors hover:bg-black/[0.05] hover:text-[var(--ys-text-muted)]"
              title="清空"
              aria-label="清空"
              @click="islandQuery = ''"
            >
              <X class="h-3.5 w-3.5" />
            </button>
          </form>
        </div>

        <!-- 右圆：搜索（灵动岛打开时它变成「搜索」按钮，与左半边接成一条胶囊） -->
        <button
          type="button"
          :title="islandOpen ? '搜索' : '搜索歌曲、歌手、专辑'"
          :aria-label="islandOpen ? '搜索' : '搜索歌曲、歌手、专辑'"
          :aria-expanded="islandOpen"
          @click="islandOpen ? submitIslandSearch() : openIsland()"
          class="relative grid w-14 shrink-0 place-items-center rounded-full border bg-white/90 shadow-[0_8px_30px_rgba(0,0,0,0.10)] backdrop-blur-xl transition-[border-radius,color] duration-300 ease-out motion-reduce:duration-0"
          :class="[
            islandOpen
              ? 'rounded-l-none border-l-0 border-[var(--ys-accent)] bg-[var(--ys-accent)] text-white'
              : 'border-[var(--ys-border)] text-[var(--ys-text-aux)] active:text-[var(--ys-accent)]',
          ]"
        >
          <span class="relative grid place-items-center">
            <Search v-if="!islandOpen" class="h-[19px] w-[19px]" />
            <ArrowRight v-else class="h-[19px] w-[19px]" />
            <!-- 2026-10-28 用户口径：「取消灵动岛搜索按钮的绿点」——
                 这颗「正在播放」绿点已撤掉，呼吸绿点改由左上角 AI 图标承担。
                 chartRelocation.test.mjs 有反向断言钉住这条，别再加回来。 -->
          </span>
        </button>
      </div>
    </nav>

    <!-- 灵动岛展开时的「点外面就收」透明层：在岛之下、内容之上 -->
    <div
      v-if="islandOpen"
      class="fixed inset-0 z-20 sm:hidden"
      @click="closeIsland"
      aria-hidden="true"
    ></div>

    <!-- ════════════ 「更多」右侧抽屉（手机低频入口） ════════════
         方向与 ApiDrawer（左）相反：这个从右滑入，跟触发它的「更多」按钮同侧。 -->
    <Teleport to="body">
      <Transition
        enter-active-class="transition-opacity duration-300 ease-out"
        enter-from-class="opacity-0"
        enter-to-class="opacity-100"
        leave-active-class="transition-opacity duration-200 ease-in"
        leave-from-class="opacity-100"
        leave-to-class="opacity-0"
      >
        <div
          v-if="showMoreDrawer"
          class="fixed inset-0 z-50 bg-black/40 backdrop-blur-xs sm:hidden"
          @click="showMoreDrawer = false"
        ></div>
      </Transition>
      <Transition
        enter-active-class="transition-transform duration-300 ease-out motion-reduce:duration-0"
        enter-from-class="translate-x-full"
        enter-to-class="translate-x-0"
        leave-active-class="transition-transform duration-200 ease-in motion-reduce:duration-0"
        leave-from-class="translate-x-0"
        leave-to-class="translate-x-full"
      >
        <aside
          v-if="showMoreDrawer"
          class="fixed inset-y-0 right-0 z-50 flex w-[280px] max-w-[85vw] flex-col bg-white/85 shadow-[0_28px_72px_rgba(0,0,0,0.18)] backdrop-blur-2xl sm:hidden"
          aria-label="更多页面"
        >
          <div class="flex h-14 shrink-0 items-center justify-between border-b border-[var(--ys-border)] px-4 pt-[var(--safe-top)]">
            <b class="text-[15px] font-semibold tracking-[-0.01em] text-[var(--ys-text)]">更多</b>
            <button
              @click="showMoreDrawer = false"
              class="grid h-8 w-8 place-items-center rounded-full text-[var(--ys-text-muted)] transition-colors hover:bg-black/[0.05] hover:text-[var(--ys-text)]"
              title="关闭"
              aria-label="关闭"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
          <nav class="min-h-0 flex-1 space-y-1 overflow-y-auto p-3">
            <button
              v-for="item in moreItems"
              :key="item.id"
              @click="goView(item.id)"
              :class="[
                'ys-press flex w-full items-center gap-3 rounded-[8px] px-3 py-3 text-[13px] font-medium',
                currentView === item.id
                  ? 'bg-white text-[var(--ys-text)] shadow-[0_1px_2px_rgba(0,0,0,0.06)] ring-1 ring-black/[0.04]'
                  : 'text-[var(--ys-text-muted)] hover:bg-black/[0.05] hover:text-[var(--ys-text)]'
              ]"
            >
              <component :is="item.icon" class="h-[18px] w-[18px] shrink-0" />
              <span class="flex-1 text-left">{{ item.name }}</span>
              <!-- 下载住进抽屉后，进行中的数量在这里也看得到（与标签栏入口同一个数） -->
              <span
                v-if="item.id === 'download' && downloadManager.activeCount.value > 0"
                class="shrink-0 rounded-full bg-[var(--ys-accent)] px-1.5 py-px text-[10px] font-semibold text-white"
              >{{ downloadManager.activeCount.value }}</span>
            </button>

            <!--
              设置（2026-11-25 用户：「侧边栏的系统导航可以去掉了.」之后，手机端从这里进）。
              桌面侧栏左下角有「设置」+ 分类展开；手机没有侧栏，就在抽屉里给一条入口，
              分类由设置页自己的窄屏 chips 选（AppSettings.vue 的 pickMobileGroup）。
            -->
            <button
              @click="navigateTo('settings'); showMoreDrawer = false"
              :class="[
                'ys-press flex w-full items-center gap-3 rounded-[8px] px-3 py-3 text-left text-[13px] font-medium',
                currentView === 'system' && segmentOf('system') === 'settings'
                  ? 'bg-white text-[var(--ys-text)] shadow-[0_1px_2px_rgba(0,0,0,0.06)] ring-1 ring-black/[0.04]'
                  : 'text-[var(--ys-text-muted)] hover:bg-black/[0.05] hover:text-[var(--ys-text)]'
              ]"
            >
              <Settings class="h-[18px] w-[18px] shrink-0" />
              <span class="flex-1 text-left">设置</span>
            </button>

            <!-- 任务状态（手机：抽屉里看；桌面：侧栏底部） -->
            <template v-if="statusItems.length">
              <p class="mb-1 mt-4 px-3 text-[11px] font-medium text-[var(--ys-text-aux)]">任务状态</p>
              <button
                v-for="s in statusItems" :key="s.id"
                @click="goView(s.tab); showMoreDrawer = false"
                class="ys-press flex w-full items-center gap-2 rounded-[8px] px-3 py-2 text-left text-[12px] text-[var(--ys-text-muted)] hover:bg-black/[0.05] hover:text-[var(--ys-text)]"
                :title="s.label"
              >
                <component :is="s.icon" class="h-3.5 w-3.5 shrink-0" :class="s.iconClass" />
                <span class="min-w-0 flex-1 truncate">{{ s.label }}</span>
                <span class="shrink-0 rounded-full px-1.5 py-0.5 text-[10px] font-medium" :class="s.badgeClass">{{ s.count }}</span>
              </button>
            </template>
          </nav>
          <div class="shrink-0 border-t border-[var(--ys-border)] p-3 pb-[calc(0.75rem+var(--safe-bottom))]">
            <button
              v-if="updateEntry"
              @click="showUpdateModal = true"
              class="mb-2 flex w-full min-w-0 items-center gap-1.5 rounded-full border px-3 py-2 text-[11px] font-medium transition-colors"
              :class="updateEntry.tone === 'done'
                ? 'border-[var(--ys-accent-soft)] bg-[var(--ys-accent-soft)] text-[var(--ys-accent)]'
                : 'border-[var(--ys-border)] bg-white text-[var(--ys-text)]'"
              :title="updateEntry.tone === 'done' ? '新版本已安装，点击重启生效' : '有新版本可更新，点击查看'"
            >
              <ArrowUpCircle class="h-3.5 w-3.5 shrink-0 text-[var(--ys-accent)]" :stroke-width="1.9" />
              <span class="min-w-0 flex-1 truncate text-left">{{ updateEntry.label }}</span>
              <span
                v-if="updateEntry.tone === 'new'"
                class="shrink-0 rounded-full bg-[var(--ys-accent-soft)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--ys-accent)]"
              >更新</span>
            </button>
            <button
              @click="navigateTo('sources')"
              class="flex w-full min-w-0 items-center gap-1.5 rounded-full border border-[var(--ys-border)] bg-white px-3 py-2 text-[var(--ys-text-muted)] transition-colors hover:bg-[var(--ys-surface-hover)] hover:text-[var(--ys-text)]"
              :title="`当前音源：${activeSourceMeta?.name || '未设置'} —— 点开管理音源`"
            >
              <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="activeSourceMeta ? 'bg-[var(--ys-ok)]' : 'bg-[var(--ys-warn)]'"></span>
              <span class="truncate text-[11px]">{{ activeSourceMeta?.name || '音源' }}</span>
            </button>
          </div>
        </aside>
      </Transition>
    </Teleport>

    <!-- ── 全局下载队列抽屉（快捷查看；完整页面见「下载」视图） ── -->
    <DownloadDrawer :active-source="activeSourceMeta" @open-full="openQueuePage" />

    <!--
      下载目录弹窗**全局挂一次**：它由 `downloadManager.showDirModal` 驱动，
      「发现」页等多处按钮都会打开它，不能绑在下载抽屉的 `v-if` 里
      —— 抽屉关着时点了没反应（见组件内注释）。
    -->
    <DownloadDirModal />

    <!-- ── 开放接口弹窗（入口在「设置 → 关于」，不再挂在品牌按钮上） ── -->
    <ApiModal v-model="showApiDrawer" />
    <AssistantDrawer v-model="showAssistant" />

    <!-- ── 版本更新弹窗（侧栏底部入口点开；内容复用系统页那张 UpdateCard） ── -->
    <UpdateModal :open="showUpdateModal" @close="showUpdateModal = false" />

    <!-- ── 「更新完成」提示（版本号变化后第一次进入应用弹一次） ── -->
    <UpdateNoticeModal :notice="showUpdateNotice" @close="closeUpdateNotice" />

    <!-- ── 全局免责声明与服务条款弹窗 ── -->
    <DisclaimerModal
      v-model="showDisclaimerModal"
      :is-force="isDisclaimerForce"
    />

    <!-- 帧率探针：只有地址带 ?fps=1 时出现（真机上用来判断"卡不卡"，正式界面看不到） -->
    <FpsMeter v-if="showFpsMeter" class="fixed bottom-4 right-4 z-50" />

    <!-- 全站瞬时提示的唯一渲染点（services/feedback.js 管队列，这里只管样式与位置） -->
    <FeedbackHost />

    <PlayerBar
      :current-song="currentSong"
      :is-playing="isPlaying"
      :current-time="currentTime"
      :duration="duration"
      :show-lyrics="false"
      :is-resolving="isResolving"
      :play-mode="playMode"
      :collapsed="playerBarCollapsed"
      :sidebar-collapsed="sidebarCollapsed"
      :lyric="lyricData"
      @update:play-mode="val => playMode = val"
      @toggle-play="togglePlay"
      @prev="playPrev"
      @next="playNext"
      @seek="onSeek"
      @toggle-view="v => goView(v)"
      @volume-change="onVolumeChange"
      @toggle-collapse="playerBarCollapsed = !playerBarCollapsed"
      @toggle-fullscreen="showImmersive = true"
      @search="searchFromPlayerBar"
      @stop="stopPlayback"
    />

    <audio
      ref="audioRef"
      preload="auto"
      @timeupdate="onTimeUpdate"
      @durationchange="onDurationChange"
      @ended="onEnded"
      @play="isPlaying = true"
      @pause="isPlaying = false"
      @error="onAudioError"
    ></audio>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, onUnmounted, watch, nextTick, provide } from 'vue'
import { lxRuntime } from './engine/lx-runtime'
import { SearchAPI, SourcesAPI, NasAPI, AppAPI } from './api/client'
import { withBase } from './services/basePath.js'
import SearchView from './components/SearchView.vue'
import SourceManager from './components/SourceManager.vue'
import PlayerBar from './components/PlayerBar.vue'
import ImmersivePlayer from './components/ImmersivePlayer.vue'
import DownloadDrawer from './components/DownloadDrawer.vue'
import DownloadDirModal from './components/DownloadDirModal.vue'
import LibraryManager from './components/LibraryManager.vue'
import TidyView from './components/TidyView.vue'
import QualityView from './components/QualityView.vue'
import OrganizeView from './components/OrganizeView.vue'
import PushManager from './components/PushManager.vue'
import DownloadHub from './components/DownloadHub.vue'
import ActivityView from './components/ActivityView.vue'
import ApiModal from './components/ApiModal.vue'
import AssistantDrawer from './components/AssistantDrawer.vue'
import DisclaimerModal from './components/DisclaimerModal.vue'
import AccountManager from './components/AccountManager.vue'
import SwipePager from './components/SwipePager.vue'
import AppSettings from './components/AppSettings.vue'
import FpsMeter from './components/FpsMeter.vue'
import UpdateModal from './components/UpdateModal.vue'
import UpdateNoticeModal from './components/UpdateNoticeModal.vue'
import LogViewer from './components/LogViewer.vue'
import FeedbackHost from './components/FeedbackHost.vue'
import SegmentedControl from './components/SegmentedControl.vue'
import TidyDirChip from './components/TidyDirChip.vue'
import FnosAuthNotice from './components/FnosAuthNotice.vue'
import { appUpdate } from './services/appUpdate'
import { downloadManager } from './services/downloadManager'
import { bridgeWorker } from './services/bridgeWorker'
import { pushEngine } from './services/pushEngine'
import { loadPref, savePref, loadBool, initUiPrefs } from './services/prefs'
import {
  currentView, segState, segmentOf, goView as navBusGoView,
  onNavigate, navigateTo,
} from './services/navBus'
import { VIEWS, NAV_GROUPS, MOBILE_TAB_IDS, viewsOfGroup, segmentsOf, defaultSegment, resolveRoute } from './services/navViews'
import { SETTINGS_GROUPS, settingsGroup, setSettingsGroup } from './services/settingsGroup'
import { fail as feedbackFail } from './services/feedback'
import { pickSearchHit } from './services/fillSource'
import { invalidate } from './services/viewCache'
import { logError, logInfo, logWarn } from './services/appLog'
import { qualityLabel } from './engine/quality.js'
import { platformName } from './services/libraryFields.js'
import {
  Compass, Trophy, Cpu, Disc, Library, UserRound, ScrollText, Settings,
  Wand2, Send, Download, ListMusic, ListPlus, CloudDownload,
  MoreHorizontal, X, Loader2, AlertTriangle, Search, ArrowRight,
  Sparkles, Copy, ScanSearch, History, Gauge, ArrowUpCircle, Wrench,
  FolderTree, Github, PanelLeftOpen, PanelLeftClose, Globe, Volume2, Inbox, ChevronUp,
  SlidersHorizontal, FileText, HardDrive, Plug, Info,
} from 'lucide-vue-next'
import { sidebarStatusItems } from './services/libraryView'
import { pushNavBadge, navLabelWithBadge } from './services/sidebarBadges'

// ?fps=1 → 显示帧率探针（见 components/FpsMeter.vue）
const showFpsMeter = typeof location !== 'undefined' && location.search.includes('fps=1')

// ── 当前视图与分段：共享状态住在 navBus（2026-10-17 导航框架重做）──
// 桌面侧栏、手机底部标签栏、SwipePager、各视图的 stale 刷新 watch 读的是同一个
// currentView/segState —— 组件调 navigateTo('download','queue') 就能切页，不必知道壳的结构。

// 切视图的**唯一入口**：所有跳转（导航按钮、组件 emit、播放条按钮）都从这里过。
// 共享状态的写入与「认不出的 id 回落发现页 + warn」都在 navBus.goView 里做
// （单一数据源，别处别再拼 id）；壳只补自己的账 —— mountedSegs 懒挂载标记。
function goView(view, payload) {
  const seg = typeof payload === 'string' ? payload : undefined
  const r = navBusGoView(view, seg)
  if (r.segment) markSegMounted(r.view, r.segment)
  return payload
}

// 组件里的「查看日志」等入口通过导航总线请求切视图 —— 免去给每个组件加 emit + props。
// navigateTo 内部已经调过 navBus.goView 写了共享状态（unknown 的 warn 也在那边发），
// 这里**只补壳自己的账**：不再重复解析跳转，否则同一个 unknown id 会弹两条提示。
//
// payload 仍只有一条路由：{ chartPreview } —— 负载交给 SearchView 自己消费
// （它订阅同一个总线，见 SearchView 的 onChartNav）。
const offNavigate = onNavigate((view, payload) => {
  const seg = typeof payload === 'string' ? payload : undefined
  const r = resolveRoute(view, seg)
  if (!r.unknown && r.segment) markSegMounted(r.view, r.segment)
})

// 滑动切页的视图顺序（computed 是惰性的，即使 navItems 声明在后面也不会踩 TDZ）
const swipeOrderList = computed(() => navItems.map((item) => item.id))

// 写操作 → 数据失效（见 services/viewCache.js 的「事件失效」）：
// 下载完成意味着磁盘上多了文件，「本地曲库」「补全整理」两页的缓存就旧了。
// 不在这里直接发请求，只标过期 —— 用户切过去时（各视图的 stale watch）才刷，避免无谓的后台流量。
watch(
  () => downloadManager.completedCount.value,
  (now, before) => { if (before !== undefined && now > before) invalidate('nas', 'library') },
)

onUnmounted(offNavigate)

/**
 * 用户在授权提示条上完成了「授权目录」（FnosAuthNotice 的 granted 事件）。
 *
 * 只做一件事：把「本地曲库」「曲库管家」两页的缓存标过期 —— 授权后允许扫的根目录
 * 变了（后端 AllowedRoots 是三路授权的并集），旧目录树是错的。这里**不**立刻发请求，
 * 用户切过去时各视图自己刷（见 services/viewCache.js 的事件失效约定）。
 */
function onFnosGranted() {
  invalidate('nas', 'library')
}

/**
 * 全局轻提示（替代 alert）已搬到 `services/feedback.js` + `components/FeedbackHost.vue`。
 *
 * 老实现是 App.vue 私有的单槽位 `appToast`：只有 App.vue 自己调得到，于是 14 个页面
 * 各自造了一套提示（页脚说明、InlineNotice、alert），同一件事三种说法。
 * 现在任何组件 `fail('…', { scope: '下载设置' })` 即可：界面一句结论、细节进日志，
 * 旧 `showAppToast(text, true)` 的「点一下看日志」行为保留（level='fail' 默认开）。
 */

const showImmersive = ref(false)

// 免责声明与条款弹窗状态
const showDisclaimerModal = ref(false)
const isDisclaimerForce = ref(false)

// 开放接口抽屉
const showApiDrawer = ref(false)

// AI 助手抽屉（2026-10-26 新增）
const showAssistant = ref(false)

// 侧栏收缩（2026-10-29 用户：「增加侧栏收缩功能」）
const sidebarCollapsed = ref(loadBool('sidebarCollapsed', false))
function toggleSidebar() {
  sidebarCollapsed.value = !sidebarCollapsed.value
  savePref('sidebarCollapsed', sidebarCollapsed.value ? '1' : '0')
}

/**
 * 设置入口（2026-11-25 用户第二次口径）：
 *   「设置的样式依旧保持其他侧边栏的样式,选中状态框和颜色.并且我觉得这个不应该是个顶上
 *     加一个弹出框,而是一个展开框,点击其他区域不会自动收缩。」
 * → 展开框是**普通块级元素**（模板里没有 absolute），展开就撑开侧栏、按钮被顶上去；
 *   没有 outside-click 收起，只有再点一次「设置」才收。
 *   分类行用的就是导航项那套 class（13px/medium、radius-control、选中白底+1px 结构线、
 *   图标转 accent）—— 与「系统」导航项移除后的观感一致。
 *   选分类 = setSettingsGroup + 落到 system/settings；「日志」走 navigateTo('logs')。
 */
const settingsOpen = ref(false)
const SETTINGS_ICONS = {
  general: SlidersHorizontal,
  download: Download,
  files: FileText,
  storage: HardDrive,
  integration: Plug,
  recommend: Sparkles,
  logs: ScrollText,
  about: Info,
}
/** 「设置」这颗按钮亮不亮：停在 system 页（设置或日志）就算选中。 */
const settingsActive = computed(() => currentView.value === 'system')
/** 分类行各自的选中态：日志类看当前分段，其余看当前分类。 */
function settingsGroupOn(id) {
  if (currentView.value !== 'system') return false
  if (id === 'logs') return segmentOf('system') === 'logs'
  return segmentOf('system') !== 'logs' && settingsGroup.value === id
}
function toggleSettings() {
  // 折叠态下没有横向空间放分类行，先展开侧栏再打开列表。
  if (sidebarCollapsed.value) {
    sidebarCollapsed.value = false
    savePref('sidebarCollapsed', '0')
    settingsOpen.value = true
    return
  }
  settingsOpen.value = !settingsOpen.value
}
function openSettingsGroup(id) {
  // 2026-11-25 用户：「展开框点击里面的设置也不要收」→ 选分类后列表保持展开，
  // 只有再点一次「设置」才收（按钮自己 toggle）。
  if (id === 'logs') {
    navigateTo('logs')
    return
  }
  setSettingsGroup(id)
  navigateTo('settings')
}

/**
 * 侧栏底部「待处理」图标弹出的明细层（2026-11-25 用户：「任务状态也改为图标，放在同一行」）。
 * 原来它是常驻的一整块列表，占着侧栏 60–120px 的高度，而它大多数时候是空的；
 * 现在收成一颗图标 + 条数角标，点开才在上面浮出明细。数据源没变（statusItems）。
 */
const showStatusPop = ref(false)
const statusRowRef = ref(null)
const statusPendingCount = computed(() =>
  statusItems.value.reduce((n, s) => n + (Number(s.count) || 0), 0))
function onDocPointerDown(e) {
  if (showStatusPop.value) {
    const row = statusRowRef.value
    if (row && !row.contains(e.target)) showStatusPop.value = false
  }
  // 设置分类框**不**在这里收起：用户要的是展开框，点别处不自动收缩，
  // 只有再点一次「设置」才收（见 toggleSettings）。
}
onMounted(() => document.addEventListener('pointerdown', onDocPointerDown, true))
onUnmounted(() => document.removeEventListener('pointerdown', onDocPointerDown, true))

// 应用版本号（侧栏底部显示，2026-10-29 用户要求）
const appVersion = ref('')
/** 项目主页（侧栏底部的版本号 / 互联网图标都指向这里）。 */
const PROJECT_URL = 'https://github.com/liwenyao016828/fnmusic'
const PROJECT_URL_LABEL = 'GitHub' 

// 手机「更多」右侧抽屉（次要入口：整理 / 音源 / 账号 / 系统）。
// 用户口径：「说『样式』指的是呈现方式，不是位置；次要入口要做右侧抽屉」。
const showMoreDrawer = ref(false)
// 切了视图就收抽屉 —— 不管跳转来自抽屉里的按钮还是别处（navigateTo 深链）
watch(currentView, () => { showMoreDrawer.value = false })

// 设置展开框：点侧栏其它页面就收（用户 2026-11-25：「点击侧边栏的其他页面需要收」）。
// 只认「离开 system」这一种情况 —— 在框里选分类也是切页（→ system/settings 或 logs），
// 那种必须保持展开（用户同一天先说「展开框点击里面的设置也不要收」）。
watch(currentView, (v) => { if (v !== 'system') settingsOpen.value = false })

/**
 * 侧栏底部的「版本更新」入口（用户 2026-10-24：「检测到更新后显示有更新的窗口，
 * 点击后弹窗更新页面」）。
 *
 * 只在**真有事**时占位：有新版本、正在下载/安装、或已装好等重启。没更新就整条
 * 不渲染 —— 侧栏底部是常驻区，挂一个永远灰着的「已是最新」就是噪音。
 */
const showUpdateModal = ref(false)
// «更新完成»提示：非 null 时渲染 UpdateNoticeModal（见 template）。
//
// 必须放在 setup 顶层：它以前被误写在下面 updateEntry 这个 computed 的**函数体里**
// （2026-10-25），于是每次 updateEntry 重算都新建一份 null，闭包里的那份和模板读到的
// 那份还不是同一个——弹窗永远拿不到值。功能「写完了却不出现」，查了很久。
//
// 2026-10-25 第二次修（用户：「升级日志，很多东西都不显示」）：以前这里是自己的一份
// `ref(null)`，`ensureNotice()` 返回什么就存什么 —— 于是 appUpdate 在后台把 release
// 说明补进 `notice` 时，弹窗读的还是当初那份**没有说明**的副本，永远补不上。
// 现在直接绑服务里那个 ref：弹窗和「补说明」看到的是同一份数据。
const showUpdateNotice = appUpdate.notice
// 关掉即确认：通知后端「这个版本的提示已经给过了」，下次启动不再弹。
function closeUpdateNotice() {
  showUpdateNotice.value = null
  appUpdate.ackNotice()
}
const updateEntry = computed(() => {
  const { phase, hasUpdate, installed, latest, progress, checking } = appUpdate
  if (installed.value) return { label: '更新已装好，点重启', tone: 'done' }
  if (phase.value === 'installing' || phase.value === 'ready') return { label: '正在安装新版本…', tone: 'busy' }
  if (phase.value === 'downloading') return { label: `正在下载新版本 ${progress.value}%`, tone: 'busy' }
  if (hasUpdate.value) return { label: `发现新版本 v${latest.value || ''}`, tone: 'new' }
  // 首次静默检查还没出结果时给一条极轻的占位，避免「点了没反应」的观感。
  if (checking.value) return { label: '正在检查更新…', tone: 'busy' }
  return null
})

// 播放条收起状态（用户 2026-09-28：「播放时，在右边增加一个收缩图标」）。
// 只影响这一条栏，不打断音频播放；展开入口在细条上。
const playerBarCollapsed = ref(false)

// 播放栏发起的搜索（用户 2026-09-28 定：搜索的入口在播放栏，发现页不再放搜索框）。
// nonce 是给 SearchView 的触发信号 —— 同一个词连搜两次也要能跑起来。
const barSearchQuery = ref('')
const barSearchNonce = ref(0)
function searchFromPlayerBar(q) {
  barSearchQuery.value = q
  goView('search')
  barSearchNonce.value += 1
}

// ── 手机底部「灵动岛」搜索（2026-10-18）──
//
// 手机上搜索的入口就在底部这一颗圆里（桌面端仍是播放条右下角那颗图标）。
// 展开/收回、提交三件事都只在这里做，模板只读 `islandOpen`；提交复用
// `searchFromPlayerBar` —— 搜索的落地（切到发现页 + 把词交给 SearchView）只有一条路。
const islandOpen = ref(false)
const islandQuery = ref('')
const islandInput = ref(null)

function openIsland() {
  islandOpen.value = true
  // 等输入框真的挂上来（v-if）再聚焦；没这步手机上点开只是「看到一个框」却不出键盘
  nextTick(() => islandInput.value?.focus?.())
}

function closeIsland() {
  islandOpen.value = false
  islandQuery.value = ''
}

function submitIslandSearch() {
  const q = islandQuery.value.trim()
  if (!q) {
    // 空词不搜：焦点留在框里，等用户打字（而不是把岛收了装作搜过）
    islandInput.value?.focus?.()
    return
  }
  closeIsland()
  searchFromPlayerBar(q)
}

/**
 * 手机标签栏的文字：有多个分段的视图，停在某一页时显示**那一段**的名字
 * （「发现」页里切到榜单段 → 标签写「榜单」）；其余情况仍是视图短名。
 *
 * 手机标签栏一行只放 2~3 个字，段名天然比视图名更接近「我现在看的到底是什么」，
 * 而多出来的分段器在页面顶部已经在那儿了。
 */
function mobileTabLabel(item) {
  const seg = segmentOf(item.id)
  const segs = segmentsOf(item.id)
  if (!seg || segs.length < 2) return item.short
  return segs.find((s) => s.id === seg)?.name || item.short
}


function openDisclaimer(force = false) {
  isDisclaimerForce.value = force
  showDisclaimerModal.value = true
}

// 主导航（桌面侧栏分组 + 手机底部标签栏 + 「更多」抽屉）。
//
// ⚠️ 2026-10-15 重构：**视图清单与顺序的唯一数据源已搬到 services/navViews.js**。
// 以前这里手写一份、模板里的槽位再写一份、组件里的 navigateTo 又写一份，
// 三份对不上就长出孤儿页。
//
// 2026-10-17 导航框架重做：原「曲库管家」一页塞 5 个标签（本地/推送/下载/补全/自动记录，
// 3480 行巨型组件）被拆平 —— 高频功能（下载队列、订阅）升为顶层视图，8 视图按
// 「听 / 管 / 配置」分组呈现。顺序 = 侧栏顺序 = 手指左右滑动的顺序（swipeOrderList 读它）。
// 图标按 id 在这里登记 —— navViews.js 是纯数据，不 import 组件。
const NAV_ICONS = { search: Compass, library: Library, tidy: Wand2, push: Send, download: Download, activity: History, sources: Cpu, accounts: UserRound, system: Settings }
/** 页内分段的图标（顶层页有自己的图标，段位单独一套） */
// 用户 2026-10-26：「下载-歌单更名为歌单导入，图标也修改下」——原来的 ListOrdered（三横线带序号的清单）
// 看起来像「有序列表」而不是「往队列里加东西」，换成 ListPlus（清单 + 加号），
// 正是「粘链接进来、整单加进下载队列」这个动作。
const SEGMENT_ICONS = { discover: Compass, charts: Trophy, queue: ListMusic, playlist: ListPlus, autodl: CloudDownload, logs: ScrollText, settings: Settings, complete: Sparkles, repair: Wrench, dedupe: Copy, audit: ScanSearch, records: History, quality: Gauge, organize: FolderTree }

const navItems = VIEWS.map((v) => ({ ...v, icon: NAV_ICONS[v.id] }))

/**
 * 顶部一条栏里显示的当前页面名（2026-10-18 用户口径：「把发现音乐、本地曲库等页面名，
 * 移到 logo 和音源管理那行去」）。
 * 全名取自导航注册表 navViews.js —— 各页内容区里那份重复标题已经全部撤掉，
 * 所以这里是页名的**唯一**来源，改名字只改 navViews.js。
 */
const currentViewName = computed(() => navItems.find((i) => i.id === currentView.value)?.name || '')

/**
 * 页面名的悬停简介（2026-10-18 用户口径：「把导航里的其他页面的简介也去掉改hover」）。
 * 简介只有一个出处：navViews.js 里该视图（有分段时优先取当前分段）的 `desc`。
 * 页面里那份常驻说明文字已全部撤掉 —— 用户不想一进页面就被一段灰字介绍。
 */
const currentViewDesc = computed(() => {
  const view = navItems.find((i) => i.id === currentView.value)
  if (!view) return ''
  const seg = (view.segments || []).find((s) => s.id === segmentOf(view.id))
  return seg?.desc || view.desc || ''
})

/** 桌面侧栏：按「听 / 管 / 控制台 / 配置」分组（分组只影响呈现，id 与深链不变） */
const navGroups = NAV_GROUPS.map((g) => ({
  ...g,
  items: viewsOfGroup(g.id).map((v) => ({ ...v, icon: NAV_ICONS[v.id] })),
}))

/**
 * 组名与组里唯一那条视图同名时，侧栏不再印第二遍标题（「控制台」组就是这种情况：
 * 2026-12-11 用户把原来的「看」组改名「控制台」，条目的视图名也叫控制台）。
 * 组结构不变，只是那一节改用分割线起头。
 */
function groupTitleHidden(g) {
  return g.items.length === 1 && g.items[0].name === g.name
}

/**
 * 订阅任务的导航徽标（2026-10-29 用户：订阅状态显示在「订阅更新」那一项上，
 * 不再列进左下角「任务状态」；只有 1 个任务时显示问题精简文案，多个时显示「任务进行ing」）。
 * 数据口径与 pushEngine 的轮询同源，逻辑全在 services/sidebarBadges.js（有单测钉住）。
 */
const pushBadge = computed(() => pushNavBadge({
  pushRunning: pushEngine.runningIds.value.length,
  pending: pushEngine.monitorStats.value?.pending,
  failed: pushEngine.monitorStats.value?.failed,
  missing: pushEngine.monitorStats.value?.missing,
  pendingBaseline: pushEngine.pendingBaseline.value,
}))

/** 手机底部标签栏：4 个高频视图 + 「更多」 */
const mobileTabs = MOBILE_TAB_IDS
  .map((id) => navItems.find((i) => i.id === id))
  .filter(Boolean)

/** 「更多」抽屉：其余全部视图 */
// 手机「更多」抽屉：VIEWS 里除底栏以外的全部，**跳过 navHidden**（「系统」2026-11-25 起
// 不在导航里出现，它由侧栏左下角的「设置」和抽屉里那条「设置」入口进）。
const moreItems = navItems.filter((i) => !MOBILE_TAB_IDS.includes(i.id) && !i.navHidden)

/** 段位清单（带图标），给 SegmentedControl 用 */
function decoratedSegments(view) {
  return segmentsOf(view).map((s) => ({ ...s, icon: SEGMENT_ICONS[s.id] }))
}

// ── 全局「任务状态」条（桌面侧栏底部）──
// 原来这个列表住在 LibraryManager 的侧栏里；框架重做后它是**跨页面**的关注项，
// 搬到壳里、由两个全局单例喂数据：downloadManager（下载队列）+ pushEngine（订阅/推送）。
// 补全任务与自动下载失败是各自页面内的手动操作，不进这个全局列表（用户在那两页里才看得到）。
// 顺序、文案、配色、跳转目标都由 services/libraryView.js 决定（那边有单测）；这里只翻成图标与 class。
const STATUS_ICONS = {
  'complete-running': Loader2, 'complete-failed': AlertTriangle,
  'dl-active': Loader2, 'dl-failed': AlertTriangle, 'dl-paused': Loader2,
  'push-running': Loader2, baseline: AlertTriangle,
  'push-failed': AlertTriangle, 'push-pending': Loader2, 'push-missing': AlertTriangle,
}
// 状态色（v2.28.0 飞牛化）：一律走语义令牌，别再写 emerald/amber/rose 色阶名 ——
// 那些类名的值现在虽然也是飞牛色，但语义上「进行中=绿」本来就不对（进行中是蓝）。
const STATUS_ICON_CLASS = {
  progress: 'text-[var(--ys-accent)]', warn: 'text-[var(--ys-warn)]',
  error: 'text-[var(--ys-danger)]', muted: 'text-[var(--ys-text-aux)]',
}
const STATUS_BADGE_CLASS = {
  progress: 'bg-[var(--ys-accent-soft)] text-[var(--ys-accent)]',
  warn: 'bg-[#FFF8E8] text-[#B96D00]',
  error: 'bg-[#FFF1F0] text-[var(--ys-danger)]',
  muted: 'bg-[var(--ys-surface-control)] text-[var(--ys-text-secondary)]',
}
const statusItems = computed(() =>
  sidebarStatusItems({
    download: {
      active: downloadManager.activeCount.value,
      failed: downloadManager.failedCount.value,
      paused: downloadManager.pausedCount.value,
    },
    pushRunning: pushEngine.runningIds.value.length,
    pendingBaseline: pushEngine.pendingBaseline.value,
    monitorStats: pushEngine.monitorStats.value,
  }).map((s) => ({
    ...s,
    icon: STATUS_ICONS[s.id] || AlertTriangle,
    iconClass: STATUS_ICON_CLASS[s.tone] || STATUS_ICON_CLASS.muted,
    badgeClass: STATUS_BADGE_CLASS[s.tone] || STATUS_BADGE_CLASS.muted,
    go: () => goView(s.tab),
  })),
)

// ── 页内分段状态 ──
// segState 本身住在 navBus（共享：DownloadHub 等子组件也读 segmentOf），
// 壳里只加一本**懒挂载账**：与 SwipePager 对「页面」的策略一致 —— 访问过就留着，
// 段位之间来回切不重建组件、不重新请求（mountedSegs 记住挂过哪些段；v-show 控制显示）。
const mountedSegs = ref({})

function markSegMounted(view, segment) {
  mountedSegs.value = { ...mountedSegs.value, [`${view}:${segment}`]: true }
}

/** 切段（模板里分段器 @update:model-value 调它） */
function setSegment(view, seg) {
  const r = resolveRoute(view, seg)
  if (r.view !== view) return
  segState.value = { ...segState.value, [view]: r.segment }
  if (r.segment) markSegMounted(r.view, r.segment)
}

/** 这一段是否已经挂载过（懒挂载：没访问过的段不挂载，省掉它启动时的请求） */
function segMounted(view, seg) {
  return !!mountedSegs.value[`${view}:${seg}`]
}

/**
 * 传给 SwipePager 的分段表：{ 视图 id: [段 id, ...] }。
 *
 * ⚠️⚠️ 2026-10-29（第六次改版，修用户报的「看不到大导航里的页面了」）：
 * 内层滑轨的**全部开关**就是这个 prop —— SwipePager 只认 `props.innerSegs`
 * （见它的 innerHasRail / railList）。之前一直没传，于是：
 *   · 内层滑轨从不启用，组件永远走 `<slot v-else name="view-XXX">` 那条老分支；
 *   · 而 App.vue 已经改成写 `#page-head-*` + `#inner-*` 槽（没有 `#view-*`），
 *     老分支渲染空插槽 → **整页空白**。
 * 传上之后：滑轨链 = 视图×分段（曲库 → 整理/补全 → 整理/修复 → … → 订阅），
 * 页内换段只动内容、页头的小导航钉住，跨页时整块（含小导航）一起横滑。
 */
const innerSegsMap = computed(() => {
  const map = {}
  for (const v of VIEWS) {
    const ids = segmentsOf(v.id).map((sg) => sg.id)
    if (ids.length > 1) map[v.id] = ids
  }
  return map
})

// 启动时把默认段标为已挂载（否则当前段是空白）
for (const v of VIEWS) setSegment(v.id, defaultSegment(v.id))

// 音源名可能很长（用户 2026-09-28：「音源名长了后卡片会超出屏幕，可以优化为缩小后只显示前两个字」）：
// 窄屏胶囊里只放前两个字，完整名在宽屏显示 + title 里始终能看全。
const shortSourceName = computed(() => {
  const full = (activeSourceMeta.value?.name || '').trim()
  if (!full) return '音源'
  return full.length > 2 ? full.slice(0, 2) : full
})

/**
 * 音源首字（侧栏底部那颗音源图标里显示）。
 * 2026-10-29 用户：「就用音源首字代表就可以了」——原来是两位缩写，现在收成单字。
 */
const sourceInitial = computed(() => {
  const full = (activeSourceMeta.value?.name || '').trim()
  if (!full) return '源'
  return full.slice(0, 1).toUpperCase()
})

/**
 * 从下载抽屉跳到「下载 → 队列」。
 *
 * 2026-10-17 之前这里要绕道 LibraryManager 的 tab prop + nonce watch（下载是它的
 * 二级标签）；导航框架重做后下载是顶层视图，直接深链到分段即可。
 */
function openQueuePage() {
  downloadManager.close()
  goView('download', 'queue')
}

const audioRef = ref(null)
const audioEl = ref(null)
const isPlaying = ref(false)
const isResolving = ref(false)
const currentTime = ref(0)
const duration = ref(0)
const currentSong = ref(null)
const playlist = ref([])
const currentIndex = ref(0)
const lyricData = ref('')
const transData = ref('')
/**
 * 试听通道（2026-12-06）：「换版本」抽屉里的搜索结果要能逐首放音。
 *
 * 抽屉同时挂在 TidyView / NasExplorer / OrganizeView / LiveReplacePanel 下，
 * 逐层往上 emit 会把「试听」这件事摊进四个组件；播放器本来就只有底部这一套，
 * 所以直接 provide 下去。抽屉不自己造 audio —— 两个 audio 会两首同时响，
 * 而且和全局的上一首/下一首、音量、进度全都脱节。
 */
provide('repairCandidatePlayer', { currentSong, isPlaying, isResolving, playSong, togglePlay })
const savedSource = loadPref('active_source_meta', '')
let initialSource = null
try {
  if (savedSource) initialSource = JSON.parse(savedSource)
} catch (_) {}

const activeSourceMeta = ref(initialSource)

/**
 * 启用池（多选激活，2026-09-30 用户定）：有序数组，前面的优先。
 * `activeSourceMeta` 保持 = **池首** —— 下游（播放栏、下载、曲库管家、AI 桥）全都不用改，
 * 而"池里第一个能干的"这件事由 SearchView 用 `activeSources` 现算。
 */
const activeSourceIds = ref([])
const allSourceMetas = ref([])
const activeSourceMetas = computed(() =>
  activeSourceIds.value.map(id => allSourceMetas.value.find(s => s.id === id)).filter(Boolean),
)
/** 池内挑源：给定平台 → 第一个支持它的源（都不支持则回退池首） */
function sourceIdForPlatform(platform) {
  return lxRuntime.pickSourceForPlatform(activeSourceIds.value, platform)
}

watch(activeSourceMeta, (meta) => {
  if (meta) {
    savePref('active_source_meta', JSON.stringify(meta))
  } else {
    savePref('active_source_meta', '')
  }
}, { deep: true })

const playMode = ref(loadPref('play_mode', 'sequence') || 'sequence')

watch(playMode, (val) => {
  savePref('play_mode', val)
})

// 注意：这里以前有个 watch(isPlaying) 会在「开始播放」时自动展开沉浸式播放器，
// 于是点列表里的歌、切上一首/下一首都会强制弹全屏（2026-09-27 用户反馈）。
// 现在只有用户主动操作才展开：顶栏「打开播放器」、播放条上的歌词/全屏按钮。

onMounted(async () => {
  audioEl.value = audioRef.value
  downloadManager.loadConfig()

  // 获取应用版本号（侧栏底部显示，2026-10-29 用户要求）。静默失败，不影响其他启动逻辑。
  // 注意：后端统一包了一层 {code, data}，axios 的 res.data 是这一整个 body，
  // 真正的版本号在 res.data.data.version（踩过一次：直接读 .version 会一直是空串）。
  try {
    const res = await AppAPI.getVersion()
    appVersion.value = res?.data?.version || res?.version || ''
  } catch (_) { /* 拿不到就用空字符串，侧栏不显示版本号 */ }

  // 推送引擎是全局单例（services/pushEngine.js）：8 秒轮询 + 自动补下载机器住在应用层，
  // 不再挂在某个页面的生命周期上（以前绑在 LibraryManager 的 onMounted/onUnmounted，
  // 用户不打开曲库管家就不跑 —— 这是「我没点它自己在列队」反过来的死区）。start() 幂等。
  pushEngine.start()

  // 启动 AI 解析桥工作器：让外部 AI 提交的取链任务能在本页面完成
  bridgeWorker.start()

  // 版本检查提到应用启动这一步（用户 2026-10-24：「检测到更新后显示有更新的窗口」）：
  // 以前只有进「系统」页才检查，人不进那一页就永远不知道有新版本，侧栏底部那个入口
  // 也就永远不亮。ensureChecked 每个会话只真查一次，失败静默（不打扰、不弹 toast）。
  //
  // 2026-10-25 起改成「每 15 分钟一次」（用户：「自动检查更新改为15分钟一次」）。
  // 应用在 NAS 上是常驻的，只在启动查一次等于永远查不到新版本。
  appUpdate.startAutoCheck()
  // 「更新完成后第一次进入应用，提示更新完成和版本号」：判据是版本号变了
  // （手动装 fpk / 应用中心升级同样会提示），具体规则在后端 notice.go。
  // 拿到提示就弹窗，用户看到后由弹窗自己调 ackNotice()。
  // 不 await：这段在 onMounted 最前面，后面还有一大串启动请求（音源脚本、窗口记忆…），
  // 任何一步卡住都不该让「更新完成」提示永远不出现。
  //
  // 说明文字由 ensureNotice 自己在后台补（release notes 要等一次版本检查才有），
  // 弹窗读的是 appUpdate.notice 这个 ref —— 补上了会自己重渲染，这里不用回填。
  appUpdate.ensureNotice()
  // 上次离开时如果下载/安装还在跑，回来接着轮询，别让进度丢在半路。
  appUpdate.resumeIfActive()

  // 0. 免责声明与服务条款：**只需同意一次**。
  //
  // 本地没有记录时，再向服务端确认一次（窗口记忆存在应用数据目录，多端共享）。
  // 这一步是必要的：用 IP 和用域名访问属于不同 origin，localStorage 不互通，
  // 只看本地会出现「明明同意过又弹」。
  // 加 1.5s 上限 —— 后端慢或不可用时也不能卡住启动，最多多问这一次。
  if (!loadBool('disclaimer_accepted')) {
    await Promise.race([initUiPrefs(), new Promise((r) => setTimeout(r, 1500))])
  }
  if (!loadBool('disclaimer_accepted')) {
    setTimeout(() => {
      openDisclaimer(true)
    }, 150)
  }

  // 1. 加载音源
  try {
    const res = await SourcesAPI.list()
    if (res.code === 200) {
      const srcs = res.data.sources || []
      allSourceMetas.value = srcs
      // 启用池：新字段优先；老后端只给单值 active_id 时降级成单元素池
      const poolIds = Array.isArray(res.data.active_source_ids) && res.data.active_source_ids.length
        ? res.data.active_source_ids
        : (res.data.active_id ? [res.data.active_id] : [])
      activeSourceIds.value = poolIds
      const meta = srcs.find(s => s.id === poolIds[0]) || null
      activeSourceMeta.value = meta
      // 预先加载所有已导入的音源脚本，确保主音源失效时能够秒级无缝自动容灾降级！
      for (const s of srcs) {
        try {
          const scriptRes = await SourcesAPI.getScript(s.id)
          if (scriptRes.code === 200) {
            await lxRuntime.loadScript(s, scriptRes.data.script)
          }
        } catch (e) {
          console.warn('Failed to load source:', s.id, e)
        }
      }

      // 服务型音源（按服务地址接入）没有脚本，单独登记进运行时，
      // 这样它们才能和脚本型音源一起参与取链轮询与熔断。
      try {
        const apiRes = await SourcesAPI.apiList()
        if (apiRes?.code === 200) {
          lxRuntime.setApiSources(apiRes.data?.sources || [])
        }
      } catch (e) {
        console.warn('Failed to load API sources:', e)
      }
    }
  } catch (e) {
    console.warn('Failed to load active source:', e)
  }
})

function onSourceChanged(meta) {
  activeSourceMeta.value = meta
}

/**
 * 音源管理页改动了启用池 → 同步到全局。
 * `list` 是池内各源的 meta（有序）；池首同时写进 activeSourceMeta（下游只认它）。
 */
function onPoolChanged({ ids, metas }) {
  activeSourceIds.value = Array.isArray(ids) ? ids : []
  if (Array.isArray(metas)) allSourceMetas.value = metas
  activeSourceMeta.value = (metas || []).find(m => m.id === activeSourceIds.value[0]) || null
}

function isFakeOrNoticeAudio(url) {
  if (!url || typeof url !== 'string') return true
  const lower = url.toLowerCase()
  return lower.includes('panspace') || lower.includes('notice') || lower.includes('audio_forbidden') || lower.includes('error.mp3')
}

let isSwitchingDirect = false
let currentSessionId = 0
let lastFailedSongId = null

// 日志里只留「直链域名」——完整直链带 token，写进操作日志等于把凭据摊在日志页上。
function urlHostOf(url) {
  try {
    return new URL(url, location.href).host || '未知域名'
  } catch (_) {
    return '未知域名'
  }
}

/**
 * @param {object} songOrPayload
 * @param {{exactVersion?: boolean}} [opts]
 *   exactVersion=true 表示「用户点的是这一版」：取链失败就如实报失败，
 *   不再走跨平台换源兜底 —— 试听换版本时把《晴天》播成别的版本，比不放更糟。
 */
async function playSong(songOrPayload, { exactVersion = false } = {}) {
  // 只切歌、不展开大屏：列表点歌与切歌时界面不该被全屏盖住（2026-09-27 用户反馈）

  let song = songOrPayload
  if (songOrPayload && songOrPayload.song) {
    song = songOrPayload.song
    if (songOrPayload.playlist && Array.isArray(songOrPayload.playlist) && songOrPayload.playlist.length > 0) {
      playlist.value = [...songOrPayload.playlist]
      const foundIdx = songOrPayload.index !== undefined ? songOrPayload.index : playlist.value.findIndex(s => s.id === song.id)
      currentIndex.value = foundIdx >= 0 ? foundIdx : 0
    }
  } else if (song) {
    const idx = playlist.value.findIndex(s => s.id === song.id)
    if (idx === -1) {
      playlist.value.push(song)
      currentIndex.value = playlist.value.length - 1
    } else {
      playlist.value[idx] = song
      currentIndex.value = idx
    }
  }

  if (!song) return

  // 操作日志（2026-10-26 用户口径）：正常操作也要留痕 —— 原先只有报错才写日志，
  // 用户「用了好一会儿」操作日志页也是空的。只记关键动作（播放/下载/搜索/改设置），
  // 不记暂停、拖进度这类高频小操作，免得 200 条环形缓冲被刷穿。
  const singer = song.singer || song.artist || ''
  logInfo('播放', `《${song.title || song.name || '未知曲目'}》${singer ? ' — ' + singer : ''}`)

  const thisSession = ++currentSessionId
  lastFailedSongId = null

  // 1. 立即停止上一首音频并完全卸载（使用 removeAttribute('src') 避免触发浏览器虚假 error 事件）
  if (audioRef.value) {
    try {
      audioRef.value.pause()
      audioRef.value.removeAttribute('src')
      audioRef.value.load()
    } catch (_) {}
  }
  isPlaying.value = false
  currentTime.value = 0
  duration.value = 0
  lyricData.value = ''
  transData.value = ''
  isResolving.value = true
  currentSong.value = { ...song }

  // NAS 本地音频直接播放并同步加载歌词
  if (song.source === 'nas' && song.streamUrl) {
    fetchNasLyric(song, thisSession)
    startAudioPlay(song.streamUrl, thisSession)
    isResolving.value = false
    logInfo('播放取链', `${song.title || song.name || '未知曲目'} · 本地曲库 · ${urlHostOf(song.streamUrl)}`)
    return
  }

  const sourceId = activeSourceMeta.value?.id || ''
  if (!sourceId) {
    isResolving.value = false
    // 官方协议负责搜索 / 榜单 / 歌单 / 歌词（后端内置，免脚本）；
    // 只有「把歌曲解析成可播放直链」这一步需要 LX 协议。所以这里只拦播放，不拦浏览。
    //
    // 没有可用音源时直接前往管理入口，避免依赖 iframe 可能吞掉的原生 confirm。
    goView('sources')
    return
  }

  const platform = song.source || 'kw'

  // 3. 立即并行拉取新渠道的对应歌词，无需等待音频直链解析完成
  fetchLyrics(sourceId, platform, song, thisSession)

  let resolvedUrl = ''
  let resolvedHeaders = {}
  // 跨源换源命中时记下「换到了哪家、哪一版」，成功后单独写一条换源日志
  let altHit = null
  const altPlatforms = exactVersion ? [] : ['kw', 'tx', 'kg'].filter(p => p !== platform)

  try {
    try {
      const result = await lxRuntime.getMusicUrl(sourceId, platform, song, song.quality || '320k')
      if (thisSession !== currentSessionId) return
      if (result?.url && /^https?:/.test(result.url) && !isFakeOrNoticeAudio(result.url)) {
        resolvedUrl = result.url
        resolvedHeaders = result.headers || {}
        console.log('[PLAY] Custom source resolved:', resolvedUrl)
      }
    } catch (err) {
      console.warn('[PLAY] Custom source resolution failed:', err.message)
    }

    // 智能跨源换源匹配 (Cross-platform song match fallback, 类似洛雪换源播放机制)
    // 当原平台无法解析（例如 WY 接口受限或 VIP 付费独家），自动跨平台匹配 KW、TX 的同名音轨
    if (altPlatforms.length && !resolvedUrl && thisSession === currentSessionId && song?.name) {
      console.log(`[PLAY] 原平台 [${platform}] 解析失败，启动智能跨平台换源匹配: "${song.name}"...`)

      for (const altP of altPlatforms) {
        if (resolvedUrl || thisSession !== currentSessionId) break
        try {
          const cleanName = song.name.replace(/\(.*?\)|（.*?）|\[.*?\]|【.*?】/g, '').trim() || song.name
          const query = `${cleanName} ${song.singer || ''}`.trim()
          const searchRes = await SearchAPI.search(query, altP, 1)
          const candidates = searchRes?.data?.list || searchRes?.list || []

          // M4：只认同版录音。以前的写法是「前三条里谁取链成功就播谁」——
          // 搜「晴天」可能把翻唱、Live、铃声版全当候选，取链成功≠是同一首歌。
          // 这里用 pickSearchHit（歌名归一相等 + 歌手沾边 + 时长容差）先筛，
          // 筛不中就换下一个平台，宁可不播也不播错歌。
          const cand = pickSearchHit(candidates, {
            name: song.name,
            artist: song.singer || '',
            duration: Number(song.duration || song.interval || 0) || 0,
          }, altP)
          if (!cand) {
            console.log(`[PLAY] 跨源 [${altP.toUpperCase()}] 没有同版候选，跳过`)
            continue
          }
          try {
            const matchResult = await lxRuntime.getMusicUrl(sourceId, altP, cand, song.quality || '320k')
            if (matchResult?.url && /^https?:/.test(matchResult.url) && !isFakeOrNoticeAudio(matchResult.url)) {
              resolvedUrl = matchResult.url
              resolvedHeaders = matchResult.headers || {}
              altHit = { platform: altP, name: cand.name, singer: cand.singer || '', quality: song.quality || '320k' }
              console.log(`[PLAY] 智能跨源匹配成功 [${altP.toUpperCase()}]:`, cand.name, cand.singer, resolvedUrl)
              fetchLyrics(sourceId, altP, cand, thisSession)
              break
            }
          } catch (_) {}
        } catch (e) {
          console.warn(`[PLAY] 跨源检索 [${altP}] 异常:`, e)
        }
      }
    }

    if (thisSession !== currentSessionId) return

    if (resolvedUrl && !isFakeOrNoticeAudio(resolvedUrl)) {
      startAudioPlay(resolvedUrl, thisSession, resolvedHeaders)
      const srcName = activeSourceMeta.value?.name || '当前音源'
      if (altHit) {
        // 跨源换源：把「原本要放哪家 / 最后从哪家拿到 / 具体是哪一版」写全，
        // 用户反馈「放错歌」时靠这三样就能定位。
        logWarn(
          '跨源换源',
          `${platformName(platform)} → ${platformName(altHit.platform)}：《${altHit.name}》${altHit.singer ? ' — ' + altHit.singer : ''}`,
          `source=${srcName} quality=${qualityLabel(altHit.quality)} host=${urlHostOf(resolvedUrl)}`,
        )
      } else {
        logInfo(
          '播放取链',
          `${srcName} · ${platformName(platform)} · ${qualityLabel(song.quality || '320k')} · ${urlHostOf(resolvedUrl)}`,
        )
      }
    } else {
      const srcName = activeSourceMeta.value?.name || '当前音源'
      // 播放失败：界面上只给一句结论 + 该怎么做；完整原因（音源名、平台、歌曲 id）进日志。
      // 原来这里是一个带「可能原因 1/2」的长 alert，既打断操作又把技术细节推给用户。
      // 现在走统一反馈通道：失败提示可点一下直达「日志」段（作用域写在下面那条日志里）。
      feedbackFail(`《${song.name}》解析失败 —— 换一个音源试试，详情见「日志」`)
      logError(
        '播放取链',
        `${srcName} 未能解析《${song.name}》`,
        `platform=${platform} source=${song.source || ''} songmid=${song.songmid || song.id || ''} quality=${song.quality || '320k'} attempted=${altPlatforms.length ? altPlatforms.map(platformName).join('/') : '无'}`,
      )
    }
  } finally {
    if (thisSession === currentSessionId) {
      isResolving.value = false
    }
  }
}

function playAllSongs({ songs, startIndex = 0 }) {
  if (!songs || !songs.length) return
  playlist.value = [...songs]
  logInfo('播放全部', `共 ${songs.length} 首，从第 ${startIndex + 1} 首开始`)
  if (playMode.value === 'random') {
    currentIndex.value = Math.floor(Math.random() * songs.length)
  } else {
    currentIndex.value = startIndex
  }
  playSong(playlist.value[currentIndex.value])
}

async function fetchNasLyric(song, sessionId) {
  if (!song?.path) return
  try {
    const res = await NasAPI.lyric(song.path)
    if (sessionId && sessionId !== currentSessionId) return
    if (res?.code === 200 && res.data?.lyric) {
      lyricData.value = res.data.lyric
      transData.value = ''
      console.log('[NAS LYRIC] Loaded successfully from:', res.data.source)
    }
  } catch (e) {
    console.warn('[NAS LYRIC] fetch error:', e)
  }
}

async function fetchLyrics(sourceId, platform, song, sessionId) {
  // 1. Try LX custom source lyric if source available
  if (sourceId) {
    try {
      const lrc = await lxRuntime.getLyric(sourceId, platform, song)
      if (sessionId && sessionId !== currentSessionId) return
      if (lrc?.lyric) {
        lyricData.value = lrc.lyric
        transData.value = lrc.tlyric || ''
        return
      }
    } catch (e) {
      console.warn('[LYRIC] Custom source lyric failed:', e)
    }
  }

  // 2. High-precision Universal Lyric Engine (covers 99.9% songs of all platforms)
  try {
    const duration = song.interval || song.duration || 0
    const hash = song.hash || ''
    const res = await SearchAPI.lyric(platform, song.songmid || song.id, song.name, song.singer, duration, hash)
    if (sessionId && sessionId !== currentSessionId) return
    if (res.code === 200 && res.data?.lyric) {
      lyricData.value = res.data.lyric
      transData.value = res.data.tlyric || ''
      console.log('[LYRIC] Universal lyric loaded, length:', res.data.lyric.length)
    }
  } catch (e) {
    console.warn('[LYRIC] Universal lyric failed:', e)
  }
}

let currentRawUrl = ''
let currentPlayingHeaders = {}

function startAudioPlay(url, sessionId, headers = {}) {
  if (sessionId && sessionId !== currentSessionId) return
  if (!audioRef.value) return
  currentRawUrl = url
  currentPlayingHeaders = headers || {}

  let playSrc = url
  // 通过后端流中继代理，彻底消除浏览器跨域CORS、防盗链403以及HTTPS Mixed Content阻断！
  if (playSrc.startsWith('http://') || playSrc.startsWith('https://')) {
    if (!playSrc.includes('/api/player/stream') && !playSrc.includes('/api/nas/stream')) {
      // withBase：微应用形态下页面挂在 /app/yinshu-ai 下，音频中继地址也要带前缀
      let proxyUrl = withBase(`/api/player/stream?url=${encodeURIComponent(playSrc)}`)
      const ref = headers?.referer || headers?.Referer
      if (ref) {
        proxyUrl += `&referer=${encodeURIComponent(ref)}`
      }
      playSrc = proxyUrl
    }
  }
  audioRef.value.src = playSrc
  audioRef.value.load()
  const p = audioRef.value.play()
  if (p !== undefined) {
    p.then(() => {
      isPlaying.value = true
    }).catch(e => {
      console.warn('Play prevented or error:', e)
      isPlaying.value = false
    })
  }
}

function togglePlay() {
  if (!audioRef.value) return
  if (audioRef.value.paused) {
    audioRef.value.play().then(() => { isPlaying.value = true }).catch(console.warn)
  } else {
    audioRef.value.pause()
    isPlaying.value = false
  }
}

/* 停止（2026-10-26 用户口径：播放条右侧按钮从「搜索」改为「停止」）：
   暂停并把进度归零；不动播放队列与当前曲目，再按播放可从头继续。 */
function stopPlayback() {
  if (!audioRef.value) return
  audioRef.value.pause()
  audioRef.value.currentTime = 0
  currentTime.value = 0
  isPlaying.value = false
}

function getRandomIndex() {
  if (playlist.value.length <= 1) return 0
  let nextIdx = currentIndex.value
  while (nextIdx === currentIndex.value) {
    nextIdx = Math.floor(Math.random() * playlist.value.length)
  }
  return nextIdx
}

// 手动切歌一律走「当前列表顺序」，与播放模式无关。
// 用户口径（2026-09-27）：下一首/上一首就该是当前页面歌单的下一首/上一首。
// 随机只作用于「自动续播到下一首」和「播放全部」的起始曲，见 onEnded / playAllSongs。
function playPrev() {
  if (!playlist.value.length) return
  currentIndex.value = (currentIndex.value - 1 + playlist.value.length) % playlist.value.length
  playSong(playlist.value[currentIndex.value])
}

/* 播放列表抽屉里点某一行（v2.1.64）：切到那一首，队列本身不动。
   走的是同一条 playSong 路径 —— 上一首 / 下一首仍然按当前队列顺序走。 */
function playFromQueue(idx) {
  const song = playlist.value[idx]
  if (!song) return
  currentIndex.value = idx
  playSong(song)
}

/* 播放列表抽屉头部的垃圾桶：清空队列。正在播的那首**继续播**（用户是在清列表，不是停止播放），
   只是没有「下一首」可切了 —— prev/next 里本来就对空队列有 return 兜底。 */
function clearPlaylist() {
  if (!playlist.value.length) return
  const cur = currentSong.value
  playlist.value = []
  currentIndex.value = 0
  if (cur) playlist.value = [cur]
}

function playNext() {
  if (!playlist.value.length) return
  currentIndex.value = (currentIndex.value + 1) % playlist.value.length
  playSong(playlist.value[currentIndex.value])
}

function onSeek(time) { if (audioRef.value) audioRef.value.currentTime = time }
function onTimeUpdate() { if (audioRef.value) currentTime.value = audioRef.value.currentTime }

function onDurationChange() {
  if (!audioRef.value) return
  duration.value = audioRef.value.duration || 0
}

async function onAudioError(e) {
  if (isResolving.value) return
  if (!audioRef.value || !audioRef.value.getAttribute('src')) return
  const src = audioRef.value.src || ''
  if (!src || src === window.location.href || src.endsWith('/api/player/stream?url=')) return

  const song = currentSong.value
  if (!song) return

  console.warn('[AUDIO] Audio playback error detected for:', song?.name, 'src:', src, e)
  if (song.source === 'nas') {
    isPlaying.value = false
    feedbackFail('本地文件播放失败，可能已移动、删除或目录未授权，请刷新曲库')
    logError('本地播放', `无法播放《${song.title || song.name || '未知曲目'}》`, song.path || src)
    return
  }

  // 如果后端代理流播放出错，尝试直接降级播放原始直链 URL
  if (src.includes('/api/player/stream') && currentRawUrl && currentRawUrl !== src) {
    console.log('[AUDIO] Proxy stream error, falling back directly to raw URL:', currentRawUrl)
    audioRef.value.src = currentRawUrl
    audioRef.value.load()
    audioRef.value.play().then(() => {
      isPlaying.value = true
    }).catch(err => {
      console.warn('[AUDIO] Direct playback also failed:', err)
      isPlaying.value = false
    })
    return
  }

  isPlaying.value = false
}
function onEnded() {
  if (playMode.value === 'loop') {
    if (audioRef.value) {
      audioRef.value.currentTime = 0
      audioRef.value.play().catch(console.warn)
    }
    return
  }
  if (playMode.value === 'random') {
    currentIndex.value = getRandomIndex()
    playSong(playlist.value[currentIndex.value])
    return
  }
  playNext()
}
function onVolumeChange(val) { if (audioRef.value) audioRef.value.volume = val }

function toggleFullscreen() {
  if (!document.fullscreenElement) document.documentElement.requestFullscreen().catch(console.warn)
  else document.exitFullscreen().catch(console.warn)
}
</script>
