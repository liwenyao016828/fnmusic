<template>
  <div class="relative flex min-h-0 flex-1 flex-col overflow-hidden">
    <!--
      工具条（2026-10-19 渐进式披露重构）

      改之前这一行里挤着：存储路径条（独立一整行灰底）、6 个筛选标签、
      全选、全部暂停、全部继续、全部恢复、重试失败、停止全部、清除选中、
      一键清除记录、下载设置 —— 11 个控件争一条 40px 的行。

      现在分三层：
        · 常驻：存储位置（一行小字，点击即改）+ 筛选分段 + 两个「当前真能做」的图标按钮
        · ⋯：全部恢复 / 重试失败 / 停止全部 / 一键清除记录（下载设置已搬成工具栏上的齿轮按钮）
        · 勾选了任务才浮出底部操作条（清除选中 / 全选当前筛选）
    -->
    <div class="ys-download-toolbar flex shrink-0 flex-col gap-2 border-b border-[var(--ys-border)] bg-white px-3 py-2.5 sm:px-4">
      <!--
        2026-10-25 用户：「下载-队列-去掉目录选择。移除三小点下拉框，全部恢复、重试失败、
        停止全部、去除记录都移出来。并根据屏幕大小适配图标与文字精简效果。」

        所以这一行现在是两层（原来是「路径 + 筛选 + 图标 + ⋯」挤在一行）：
          第一层：筛选分段（可横向滚）+ 批量动作（按断点精简）
          第二层：勾选后的批量条（选中了才出现，单独一行，不再和上面的按钮抢位置）
        **队列页不再有目录入口**：落盘目录在「系统 → 设置 → 存储目录」唯一一处修改，
        这里连只读路径也不摆了 —— 用户点名「去掉目录选择」，留着只读路径仍会让人误以为能点。
      -->
      <div class="flex min-w-0 flex-col gap-y-1.5">
        <!--
          筛选分段控件（沉底轨道 + 白色药丸）。
          2026-11-01（用户）：「下载页面（全部，下载中，已暂停，已停止…）这几个在移动端要
          单独一行，并且在适配的时候可以精简文字以便在一行里显示完，不用拖动条」——
          所以：
            · 移动端这一条**独占一行**（父容器 flex-col，sm 起才回到同一行）；
            · 标签文字按断点收字（`<span class="sm:hidden">` 用 2 字短名，宽屏用全名）；
            · 计数在移动端藏起来（一屏只留最必要的字）；
            · 轨道用 `overflow-hidden` + 均分（`flex-1` + `min-w-0`），**不出现横向滚动条**。
        -->
        <div class="flex w-full min-w-0 items-center gap-0.5 overflow-hidden rounded-[8px] bg-[var(--ys-surface-sunken)] p-1 sm:w-auto sm:flex-1">
          <button
            v-for="tab in filterTabs" :key="tab.id"
            @click="currentFilter = tab.id"
            :class="[
              'ys-press min-w-0 flex-1 whitespace-nowrap rounded-[8px] px-1.5 py-1 text-[11px] font-medium transition-colors sm:flex-none sm:px-2.5 sm:text-[11.5px]',
              currentFilter === tab.id
                ? 'bg-white text-[var(--ys-text)] shadow-[0_1px_2px_rgba(0,0,0,0.06)] ring-1 ring-black/[0.04]'
                : 'text-[var(--ys-text-muted)] hover:text-[var(--ys-text)]',
            ]"
          >
            <span class="sm:hidden">{{ tab.short }}</span>
            <span class="hidden sm:inline">{{ tab.name }}</span>
            <span class="ml-0.5 hidden text-[10px] opacity-60 sm:inline">{{ tab.count }}</span>
          </button>
        </div>

        <div class="ys-download-actions flex min-w-0 flex-wrap items-center justify-end gap-0.5">
          <!--
            音源冷却提示（2026-11-26 用户：「冷却时间：页面中增加冷却时间展示」）。
            只在真有源在冷却时出现 —— 正常情况下这一格不存在，不占版面。
            点进「音源管理」看全量：这里只回答「现在是不是有源在歇、还要多久」。
          -->
          <button
            v-if="coolingCount > 0"
            type="button"
            class="mr-auto flex shrink-0 items-center gap-1 rounded-full bg-amber-50 px-2 py-1 text-[11px] font-medium text-amber-700 transition-colors hover:bg-amber-100"
            :title="coolingTitle"
            @click="navigateTo('sources')"
          >
            <Snowflake class="h-3.5 w-3.5" :stroke-width="1.9" />
            <span>{{ coolingCount }} 个源冷却中</span>
            <span v-if="coolSoonest > 0" class="font-mono opacity-80">{{ coolSoonestLabel }}</span>
          </button>

          <!--
            队列的「暂停 / 继续」合成**一个常显的切换按钮**：此刻能做什么就画什么。
            用户 2026-10-25：「下载页面我怎么看到的还是没有继续的三角形图标」——
            根因不是图标错了，而是原来两个按钮都带 `v-if`（队列暂停 / 有暂停任务），
            队列正常跑着、也没人暂停过时**一个都不渲染**，用户永远等不到那个三角形。
            结果态图标会让人以为「有任务在跑」＝暂停图标，其实是「点了会暂停」；
            所以 title 必须写清动作，不能只写状态。
          -->
          <button
            @click="onToggleQueue"
            class="ys-press grid h-8 w-8 place-items-center rounded-full transition-colors hover:bg-black/[0.05]"
            :class="queueNeedsResume
              ? 'text-emerald-600 hover:text-emerald-600'
              : 'text-[var(--ys-text-muted)] hover:text-[var(--ys-text)]'"
            :title="queueNeedsResume ? '继续下载（队列已暂停或有暂停的任务）' : '暂停下载（不会删任务）'"
            :aria-label="queueNeedsResume ? '继续下载' : '暂停下载'"
          >
            <PlayCircle v-if="queueNeedsResume" class="h-4 w-4" :stroke-width="1.9" />
            <Pause v-else class="h-4 w-4" :stroke-width="1.9" />
          </button>

          <span class="mx-0.5 h-4 w-px bg-[var(--ys-border)]" aria-hidden="true"></span>
          <!-- 文字按工具栏实际宽度分三档；失败高亮不改变按钮占位。 -->
          <button
            v-for="act in queueActions" :key="act.id"
            type="button"
            :disabled="act.disabled"
            :title="act.hint ? `${act.label}：${act.hint}` : act.label"
            :aria-label="act.label"
            :class="[
              'ys-download-action ys-press flex shrink-0 items-center justify-center gap-1 whitespace-nowrap rounded-full px-2 py-1.5 text-[11.5px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-35',
              /**
               * armed = 危险动作已经在等第二次点击（2026-11-26）。这一步用**实心红**
               * 而不是再加一层浅红：浅红与旁边普通按钮的红字太像，用户分不清
               * 「刚才那次点到了没有」。
               */
              act.armed
                ? 'bg-rose-600 text-white hover:bg-rose-600'
                : act.highlight
                  ? 'text-emerald-600 hover:bg-emerald-50'
                  : act.danger
                    ? 'text-rose-600 hover:bg-rose-50'
                    : 'text-[var(--ys-text-muted)] hover:bg-black/[0.05] hover:text-[var(--ys-text)]',
            ]"
            @click="onQueueMenu(act.id)"
          >
            <component :is="act.icon" class="h-4 w-4 shrink-0" :stroke-width="1.9" />
            <span class="ys-download-action__full" aria-hidden="true">{{ act.label }}</span>
            <span class="ys-download-action__short" aria-hidden="true">{{ act.short }}</span>
          </button>
        </div>
      </div>

      <!--
        勾选后的批量动作（用户 2026-10-23：「多选歌曲后，没有出现相应的按钮」）。

        2026-10-30 用户：「下载页面中,全选后,出现的已选,继续重新下载,删除记录这些和右上角的
        恢复,失败,停止,记录重复了吧.我的建议是,去掉全选后出现的四个按钮.把全选按钮放到按序号选
        这里.取消全选也放这里.右边原来的去掉全选的位置,改为重新下载.」

        所以这一整行**删掉**了：
          · 「已选 N」不再单独占一行 —— 它已经在「按序号选」那一行的标签里
            （「按序号选（共 N 行可勾）」）+ 按钮文案「取消全选（M）」里；
          · 暂停选中 / 继续 / 停止选中：对应右上角的「暂停 / 继续」切换与「停止全部」；
          · 重新下载：移到右上角那一组（原来全选所在的位置）；
          · 删除记录：右上角本来就有「清除记录」。
        一句话：勾选只是「限定范围」，动作仍然只有一份、位置固定。
      -->
    </div>

  <div v-if="resumeConfirm" role="alert" class="mx-4 mb-2 flex shrink-0 flex-wrap items-center gap-2 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-900">
    <span class="min-w-0 flex-1">将当前队列快照中可识别的已停止 / 单项已暂停任务重新排队，并打开本页生产者闸门。整队暂停或订阅自身已停用时，自动补下载仍不会运行。</span>
    <button type="button" class="ys-press rounded-lg bg-amber-700 px-3 py-1.5 font-medium text-white" @click="confirmResumeStopped">确认全部恢复</button>
    <button type="button" class="ys-press rounded-lg px-3 py-1.5 font-medium hover:bg-amber-100" @click="resumeConfirm = false">取消</button>
  </div>

  <!--
    后台能力提示（2026-10-26 用户：「后台下载组件是不是多余了」后合并进来）。

    原来这里是独立的 `<BackendDownloadPanel />` 状态条（239 行）：它把「排队 X / 下载中 Y /
    失败 Z」再数一遍（下面筛选标签已经有了）、暂停/继续按钮再摆一组（右上角已经有了）、
    展开还给一份只读任务对照（和下面列表一模一样）。三处重复，只为一个真需求：

      · 后台现在**能不能真的下**（ready）—— 洛雪宿主没开 / 没渠道时必须明说 + 原因，
        否则用户点下载，任务会一直 pending 到超时。

    那个需求一行提示就够，于是并进队列头。任务明细与全部动作只保留下面一份，沿用
    「一条调用链，不在两处各写一套按钮」的原意。
  -->
  <div
    v-if="backendNotice"
    class="flex shrink-0 items-start gap-1.5 border-b border-[var(--ys-border)] bg-[var(--ys-surface-sunken)] px-4 py-2 text-[11px] leading-relaxed text-[var(--ys-text-muted)]"
  >
    <Info class="mt-[1px] h-3.5 w-3.5 shrink-0 text-[var(--ys-text-aux)]" :stroke-width="1.8" />
    <div class="min-w-0">
      <b class="text-[var(--ys-text)]">{{ backendNotice.title }}</b>
      <span class="whitespace-pre-wrap"> —— {{ backendNotice.body }}</span>
    </div>
  </div>

  <!-- 旧浏览器队列 → 后台队列的一次性迁移：逐条确认，没确认的下次再试，绝不静默丢 -->
  <div
    v-if="downloadManager.migration.value.active"
    class="flex shrink-0 items-start gap-2 border-b border-amber-100 bg-amber-50/70 px-4 py-2 text-[11.5px] leading-relaxed text-amber-700"
  >
    <RefreshCw class="mt-0.5 h-3.5 w-3.5 shrink-0 animate-spin" :stroke-width="1.9" />
    <span>
      正在把旧浏览器的下载记录迁移到 NAS 后台队列（还剩
      <b>{{ downloadManager.migration.value.remaining }}</b> / {{ downloadManager.migration.value.total }} 条）。
      已确认的才删除本地记录；提交失败的会留到下次启动继续，不会丢，也不会把已完成的历史重新下载。
    </span>
  </div>

  <!--
    4. 任务列表内容区

    2026-11-26 用户：「下载页面,列表太长了,看不到底部,优化一下」。

    根因不是列表没写 `overflow-y-auto`，而是它**从来没机会滚**：`flex-1 min-h-0`
    要求祖先链有确定高度，而这一页的卡片只写了 `min-h-[420px]`、没有上限 ——
    23 条任务时卡片长到 2944px，列表自身撑开到同样高度，于是滚的是整页（3064px），
    分页条被顶到最底下，用户得先滚过 23 张卡才看得见「清除记录」在哪一页。

    所以给列表**自己**一个上限。但上限不能写死：2026-11-26 第一次修的时候用了
    `calc(100dvh - 21.25rem)`，那个 21.25rem 是照某一刻的头部开销量出来的魔法数，
    窗口一变（窄屏折行、浏览器外框、飞牛面板内嵌）就对不上，用户随即反馈
    「整页高度是不是固定值」。现在的做法是**量**：读列表自己的位置、分页条高度和
    页面底部留白（--pb-clear），算出「现在还剩多少高度可用」再设 max-height，
    窗口尺寸变化时重算。见 fitList()。
  -->
  <div
    ref="listEl"
    class="download-task-list min-h-0 flex-1 space-y-2 overflow-y-auto bg-[var(--ys-surface-sunken)] p-3 sm:p-4"
    :class="bounded ? 'ys-queue-list' : ''"
    :style="bounded ? listStyle : null"
    data-hl-group="dl"
  >
    <!--
      按序号快速勾选（2026-10-23 用户：「多选框上方增加多选功能，比如输入 100 就是 0-100，
      也可以输入 11-200」）。行号 = 每行最左边那一列 #，**按当前筛选后的可见列表数**：
      筛到「失败」再输 100，选的就是失败列表里前 100 行里可勾选的那些。
    -->
    <RangeSelectBar
      v-if="filteredTasks.length"
      :total="filteredTasks.length"
      :has-selection="selectedIds.length > 0"
      :label="`按序号选（共 ${filteredTasks.length} 行可勾）`"
      @apply="onRangeApply"
      @clear="selected = new Set()"
    >
      <!--
        「全选当前」放在这里（2026-10-29 用户：「下载页面,全选当前的功能,移到下方,
        替换按序号选的文字」）。以前它在顶部那行批量动作里，用户要往上找；
        现在跟「按序号选」并排，两种「一次选一片」的手法是同一个位置、同一种心智。
        没勾选时也常驻（2026-10-25 #4 的诉求：全选不能藏在勾选之后才出现），
        列表为空时禁用但占位，避免忽隐忽现。
      -->
      <template #extra>
        <button
          type="button"
          :disabled="filteredTasks.length === 0"
          class="ys-press flex items-center gap-1 rounded-lg border border-[var(--ys-border)] bg-white px-2.5 py-1 text-[11.5px] font-medium text-[var(--ys-text-muted)] transition-colors hover:bg-black/[0.04] hover:text-[var(--ys-text)] disabled:cursor-not-allowed disabled:opacity-35"
          :title="allSelected ? '取消当前筛选下的全部勾选' : '把当前筛选下的所有行都勾上（含下载中 / 排队中）'"
          @click="onSelectionAction('all')"
        >
          <ListChecks class="h-3.5 w-3.5" :stroke-width="1.9" />
          {{ allSelected ? '取消全选' : `全选当前（${filteredTasks.length}）` }}
        </button>
      </template>
    </RangeSelectBar>

    <!-- 空状态 -->
    <div
      v-if="!filteredTasks.length"
      class="flex flex-col items-center justify-center py-24 text-center text-gray-500"
    >
      <div class="w-14 h-14 rounded-2xl bg-[var(--ys-surface-sunken)] text-gray-300 flex items-center justify-center mb-3">
        <Music2 class="w-7 h-7" />
      </div>
      <p class="text-xs font-medium text-gray-600 mb-1">
        {{ currentFilter === 'all' ? '暂无下载任务' : `暂无${currentFilterName}任务` }}
      </p>
      <p class="text-[11px] text-gray-500 max-w-xs">
        在「发现音乐」里点下载，任务会直接提交给 NAS 后台队列
      </p>
    </div>

    <!--
      任务卡片列表（2026-10-23 改：勾选框做成**卡片边框选中态**）

      用户原话：「多选框美化为卡片边框式的样式，要符合全局多选样式（音源页面的多选样式）」。
      音源页的选中态是 `ring-2 ring-emerald-500/40`（整张卡描一圈绿边），不是行首一个
      macOS 蓝方框 —— 那种方框既小又难瞄，一行 40px 高时点中它全靠运气。

      现在：**点整行就是勾选**，选中的行整张卡描绿边 + 极浅绿底，左边一个绿色勾。
      勾只是**状态显示**，不再是唯一的命中区（pointer-events-none），
      所以点它等于点卡片，不会出现「点了勾没反应」。
      ⚠️ 2026-10-25 #4：以前「在跑/排队的行不可选」，于是「全选」在下载中/排队时形同虚设，
      也没法批量暂停。现在**所有行都能勾**，能不能暂停/停止由选中后浮出的批量条按状态决定。
    -->
    <div
      v-for="(task, rowIndex) in pagedTasks"
      :key="task.id"
      :data-hl="hlAttr('dl', task._backendId || task.id)"
      :class="[
        'download-task rounded-[14px] border px-3 py-3 transition-colors select-none cursor-pointer',
        selected.has(task.id)
          ? 'border-transparent ring-2 ring-emerald-500/40 bg-emerald-50/30'
          : 'border-[var(--ys-border)] bg-white hover:border-[var(--ys-border-strong)]',
      ]"
      :title="selected.has(task.id) ? '点击取消选中' : '点击选中这一行'"
      @click="toggleSelect(task.id)"
    >
      <div class="download-task__song flex min-w-0 items-center gap-2.5">
        <div class="flex shrink-0 flex-col items-center gap-1.5">
          <span class="min-w-4 text-center font-mono text-[11px] text-[var(--ys-text-muted)] tabular-nums">
            {{ (page - 1) * pageSize + rowIndex + 1 }}
          </span>

          <!-- 选中状态指示：所有行都有（2026-10-25 #4 起在跑/排队的行也能勾）；绿勾 = 已选，灰圈 = 可点但未选 -->
          <span
            class="pointer-events-none grid h-4 w-4 shrink-0 place-items-center rounded-[6px] border transition-colors"
            :class="selected.has(task.id)
              ? 'border-emerald-500 bg-emerald-600 text-white'
              : 'border-[var(--ys-border-strong)] bg-white text-transparent'"
            aria-hidden="true"
          >
            <Check class="h-3 w-3" :stroke-width="3" />
          </span>
        </div>
        <!-- 封面（2026-11-26 用户口径：48–56px、适度圆角；歌名才是最醒目的那一格） -->
        <div class="w-[52px] h-[52px] rounded-[10px] overflow-hidden bg-[var(--ys-surface-sunken)] shrink-0 flex items-center justify-center">
          <img
            v-if="task.song.cover"
            :src="task.song.cover"
            alt=""
            referrerpolicy="no-referrer"
            class="w-full h-full object-cover"
            @error="task.song.cover = ''"
          />
          <Music2 v-else class="h-4 w-4 text-[var(--ys-text-aux)]" :stroke-width="1.8" />
        </div>
        <div class="min-w-0 flex-1">
          <p class="truncate text-[15px] font-semibold leading-tight text-[var(--ys-text)]" :title="task.song.name">
            {{ task.song.name }}
          </p>
          <p v-if="task.song.singer || task.song.album" class="mt-0.5 truncate text-xs text-[var(--ys-text-muted)]"
            :title="[task.song.singer, task.song.album].filter(Boolean).join(' · ')">
            {{ [task.song.singer, task.song.album].filter(Boolean).join(' · ') }}
          </p>

          <!-- 状态行一：状态徽标 + 音源平台灰标签（绿色只给成功，其余统一灰调） -->
          <div class="flex items-center mt-1.5 flex-wrap gap-1.5 text-[11px]">
            <!-- 后台排队中 -->
            <span
              v-if="task.status === 'pending'"
              class="rounded-full px-2 py-0.5 bg-[var(--ys-surface-sunken)] text-gray-500 flex items-center gap-1"
              title="已提交到 NAS 后台队列，前端关闭也会继续"
            >
              <Clock class="w-3 h-3 text-gray-500" />
              <span>后台排队中</span>
              <!-- 执行顺序：1 = 下一个就要开下的那条（后端现算，不是猜的） -->
              <span
                v-if="task.queuePos"
                class="ml-0.5 rounded bg-white px-1 font-mono text-[9px] text-gray-600"
                :title="`按当前调度策略，这是第 ${task.queuePos} 个要执行的任务`"
              >{{ task.queuePos === 1 ? '下一个' : `第 ${task.queuePos} 位` }}</span>
            </span>

            <!-- 后台下载中 -->
            <span
              v-else-if="task.status === 'downloading'"
              class="rounded-full px-2 py-0.5 bg-emerald-50 text-emerald-700 flex items-center gap-1 font-medium"
              title="NAS 正在解析并下载；原平台无链时会尝试其他已配置渠道，以最终结果为准"
            >
              <Loader2 class="w-3 h-3 animate-spin text-emerald-600" />
              <span>解析与下载中</span>
            </span>

            <!-- 已暂停 -->
            <span
              v-else-if="task.status === 'paused'"
              class="rounded-full px-2 py-0.5 bg-amber-50 text-amber-600 flex items-center gap-1 font-medium"
            >
              <Pause class="w-3 h-3 text-amber-500" />
              <span>已暂停</span>
            </span>

            <!-- 下载成功 -->
            <span
              v-else-if="task.status === 'success'"
              class="rounded-full px-2 py-0.5 bg-green-100 text-green-800 flex items-center gap-1 font-medium"
            >
              <Check class="w-3 h-3" />
              <span>已保存至 NAS</span>
            </span>

            <!--
              已被新版替换（请求 #3）：同一首歌 / 同一个落盘文件后来又被成功下了一份
              （重新下载、换源、音质升级都算）。它当年确实成功了，只是盘上现在躺的是
              更新的那份 —— 混在「已完成」里会让人以为盘上是这个版本。
              时刻是替换**发生**的那一刻（较晚那条成功任务的 updatedAt），不是提交时间。
              判定与时刻都来自 services/downloadTimeline.js，见 downloadManager 的 applyReplaced。
            -->
            <span
              v-else-if="task.status === 'replaced'"
              class="rounded-full px-2 py-0.5 bg-[var(--ys-surface-sunken)] text-gray-500 flex items-center gap-1"
              title="这条下成功了，但盘上已经是同一首歌更新的版本（重新下载 / 换源 / 音质升级）—— 文件没有被删，是被新版覆盖了"
            >
              <Check class="w-3 h-3 text-gray-400" />
              <span>已被新版替换</span>
            </span>

            <!--
              下载失败：徽标给一句 4~6 字的结论（平台无此档 / 洛雪宿主未开 / 写盘失败…），
              具体原因链在下面单独一行摊开 —— 以前只把整串塞进 title 悬停，
              用户根本看不到（issue #10 原话「个别下载任务成功，歌单全部失败，这是废了吗」）。
            -->
            <span
              v-else-if="task.status === 'failed'"
              class="rounded-full px-2 py-0.5 bg-rose-50 text-rose-600 flex items-center gap-1"
              :title="task.error || '下载失败'"
            >
              <AlertCircle class="w-3 h-3 text-rose-500 shrink-0" />
              <span>{{ explainFailure(task.error).label }}</span>
            </span>

            <!--
              已停止：点过「停止全部」/ 订阅行「停止」后留下的任务。
              ⚠️ 这一档以前**连状态文字都没有**，右侧也没有任何按钮 ——
              用户看得到任务却动不了（2026-09-22 反馈：「下载-停止后，已停止增加恢复下载」）。
            -->
            <span
              v-else-if="task.status === 'stopped'"
              class="rounded-full px-2 py-0.5 bg-[var(--ys-surface-sunken)] text-gray-500 flex items-center gap-1"
              :title="task.error || '已被用户停止'"
            >
              <Square class="w-3 h-3 text-gray-500" />
              <span>已停止</span>
            </span>

            <!-- 音源平台：灰底低调标签（规格第 3 条：与状态同行、不抢色） -->
            <span
              class="rounded-full bg-[var(--ys-surface-hover)] px-2 py-0.5 text-[var(--ys-text-muted)]"
              :title="`原歌曲平台：${platformName(task.song.source || task.platform)}`"
            >{{ platformName(task.song.source || task.platform) }}</span>
            <!--
              每行自己的「什么时候成的 / 什么时候失败的」（请求 #3）。
              权威时刻是后端 updatedAt（终态时 = 结束时刻），不是提交时间 addedAt ——
              失败任务以前只有提交时间可看，界面写「11:00 前」其实是在说提交时刻。
              拿不到 updatedAt 时标「约」，不假装精确。被替换的行额外说清替换发生在多久前。
            -->
            <div v-if="taskAgeText(task) || task.status === 'replaced'" class="mt-1 flex flex-wrap items-center gap-1.5">
              <span
                v-if="taskAgeText(task)"
                class="download-task__pill tabular-nums"
                :class="task.status === 'failed' ? 'download-task__pill--fail' : ''"
                :title="taskTimeTitle(task)"
              >
                <Clock class="h-3 w-3 shrink-0" :stroke-width="1.8" />
                {{ taskAgeText(task) }}
              </span>
              <span
                v-if="task.status === 'replaced' && taskReplacementAgeText(task)"
                class="download-task__pill tabular-nums"
                :title="task.replacedBy ? `新版本任务：${task.replacedBy}` : ''"
              >{{ taskReplacementAgeText(task) }}</span>
            </div>
          </div>
        </div>
      </div>

      <div class="download-task__details min-w-0 space-y-2">
        <div class="flex flex-wrap items-center gap-1.5 text-[11px]">
          <span class="download-task__pill">
            音质 <b>{{ downloadManager.qualityLabel(task.quality) || '最高音质' }}</b>
          </span>
          <span v-if="task.path || task.actualFormat" class="download-task__pill">
            <template v-if="taskFormat(task)">格式 <b>{{ taskFormat(task) }}</b></template>
            <template v-else>格式未知</template>
          </span>
          <span
            v-if="task.resolvedQuality && task.resolvedQuality !== task.quality && task.resolvedQuality.toUpperCase() !== taskFormat(task)"
            class="download-task__pill"
            title="后台实际取到的音质"
          >实际 <b>{{ task.resolvedQuality }}</b></span>
          <span v-if="task.attempts > 0" class="download-task__pill">
            重试 <b>{{ task.attempts }} 次</b>
          </span>
          <span
            v-if="task.resolvedSource"
            class="download-task__pill min-w-0 max-w-full"
            :title="`实际音频平台：${platformName(task.resolvedSource)}${task.resolvedSourceDetail ? `；实际音源：${task.resolvedSourceDetail}` : ''}${task.resolvedSource !== task.platform ? `；原歌曲平台：${platformName(task.platform)}` : ''}`"
          >
            音频 <b class="truncate">{{ platformName(task.resolvedSource) }}<template v-if="task.resolvedSourceDetail"> · {{ task.resolvedSourceDetail }}</template></b>
          </span>
          <span
            v-if="task.dupCount > 1"
            class="rounded-full bg-rose-50 px-2 py-0.5 text-rose-600"
            :title="`同一首歌有 ${task.dupCount} 条失败记录（不同来源/不同时间提交），这里只列最新一条`"
          >共 {{ task.dupCount }} 条</span>
          <SelectField
            v-if="task.status === 'failed'"
            compact
            class="w-[112px]"
            :model-value="task.pinScript || ''"
            :options="sourceOptions"
            hint="只用这个音源重试；取不到会明确报错，不偷偷换别的源"
            @click.stop
            @update:model-value="v => onTaskScriptPick(task, v)"
          />
          <SelectField
            v-if="task.status === 'failed'"
            compact
            class="w-[104px]"
            :model-value="task.quality"
            :options="downloadManager.QUALITY_OPTIONS"
            hint="为该任务单独指定音质后重试"
            @click.stop
            @update:model-value="v => onTaskQualityPick(task, v)"
          />
        </div>

        <!--
          正在下载的「常见信息」（2026-11-26 用户：「『正在下载』标签：在现有标签后
          增加渠道、下载进度、预计时间等常见信息。」）

          渠道取后端上报的「此刻在打哪条源」（progress.source），进度/速度/剩余由
          下载器边搬字节边回传（200ms 一次，队列做滑动平均）。拿不到长度时（对端没给
          Content-Length）只显示已下字节数，不画进度条 —— 画一条永远停在 0% 的灰条
          比不画更容易被当成卡住。
        -->
        <div v-if="task.status === 'downloading'" class="mt-1 space-y-1">
          <div class="flex flex-wrap items-center gap-1.5 text-[10px]">
            <span
              v-if="activeChannel(task)"
              class="rounded bg-emerald-50 px-1.5 py-0.5 font-mono text-emerald-700"
              :title="`此刻正在用的取音源：${activeChannel(task)}`"
            >源 {{ activeChannel(task) }}</span>
            <span v-if="progressPercent(task) !== null" class="font-mono text-emerald-700">{{ progressPercent(task) }}%</span>
            <span v-if="downloadedText(task)" class="font-mono text-gray-500">{{ downloadedText(task) }}</span>
            <span v-if="speedText(task)" class="font-mono text-gray-500">{{ speedText(task) }}</span>
            <span v-if="etaText(task)" class="text-gray-500">剩余 {{ etaText(task) }}</span>
            <span v-else-if="progressPercent(task) === null" class="text-gray-400">正在解析直链…</span>
          </div>
          <div
            v-if="progressPercent(task) !== null"
            class="h-1 overflow-hidden rounded-full bg-[var(--ys-surface-sunken)]"
            role="progressbar"
            :aria-valuenow="progressPercent(task)"
            aria-valuemin="0"
            aria-valuemax="100"
          >
            <div class="h-full rounded-full bg-[var(--ys-accent)] transition-[width] duration-300" :style="{ width: progressPercent(task) + '%' }"></div>
          </div>
        </div>

        <div v-if="task.path" class="flex min-w-0 items-center gap-1.5 text-xs text-[var(--ys-text-muted)]">
          <Folder class="h-4 w-4 shrink-0" :stroke-width="1.8" aria-hidden="true" />
          <span class="truncate" :title="task.path">{{ task.path }}</span>
        </div>

        <!--
          失败原因链：把后端拼好的「原生：…；洛雪：…；外挂池：…」摊开成几行。
          只在失败任务上出现，且只在真有明细时出现 —— 成功/排队中的行不多占一像素。
        -->
        <ul
          v-if="task.status === 'failed' && explainFailure(task.error).detail.length"
          class="mt-1 space-y-0.5 text-[10px] leading-4 text-rose-500/90"
        >
          <li v-for="(line, li) in explainFailure(task.error).detail" :key="li" class="truncate" :title="line">
            · {{ line }}
          </li>
        </ul>
      </div>

      <div class="download-task__actions flex shrink-0 items-center gap-1.5">
        <!-- 排队或下载中：暂停按钮 -->
        <button
          v-if="task.status === 'pending' || task.status === 'downloading'"
          @click.stop="downloadManager.pauseTask(task.id)"
          class="download-task__button bg-amber-50 text-amber-700 hover:bg-amber-100"
          title="暂停下载"
          aria-label="暂停下载"
        >
          <Pause class="h-4 w-4" />
        </button>

        <!-- 已暂停：继续按钮 -->
        <button
          v-if="task.status === 'paused'"
          @click.stop="downloadManager.resumeTask(task.id)"
          class="download-task__button bg-emerald-50 text-emerald-700 hover:bg-emerald-100"
          title="继续下载"
          aria-label="继续下载"
        >
          <PlayCircle class="h-4 w-4" :stroke-width="1.9" />
        </button>

        <!--
          已停止：恢复下载。
          `resumeTask` 会复位 `_aborted`（否则 `executeTask` 一进去就 return），
          所以这里直接调它即可，service 层不需要改。
        -->
        <button
          v-if="task.status === 'stopped'"
          @click.stop="downloadManager.resumeTask(task.id)"
          class="download-task__button bg-emerald-50 text-emerald-700 hover:bg-emerald-100"
          title="恢复下载（重新排队并继续）"
          aria-label="恢复下载"
        >
          <PlayCircle class="h-4 w-4" :stroke-width="1.9" />
        </button>

        <!-- 排队中/下载中/已暂停：取消并停止按钮 -->
        <button
          v-if="task.status === 'pending' || task.status === 'downloading' || task.status === 'paused'"
          @click.stop="downloadManager.cancelTask(task.id)"
          class="download-task__button download-task__button--neutral"
          title="停止并取消此任务"
          aria-label="停止并取消此任务"
        >
          <Square class="h-4 w-4" />
        </button>

        <button
          v-if="task.status === 'failed'"
          @click.stop="downloadManager.retryTask(task.id)"
          class="download-task__button bg-rose-50 text-rose-700 hover:bg-rose-100"
          title="重新下载"
          aria-label="重新下载"
        >
          <RotateCw class="h-4 w-4" />
        </button>

        <!-- 已完成（含已被替换的那条）：用当前默认音质再下一次 -->
        <button
          v-if="task.status === 'success' || task.status === 'replaced'"
          @click.stop="downloadManager.redownloadTasksByIds([task.id])"
          class="download-task__button bg-rose-50 text-rose-700 hover:bg-rose-100"
          title="重新下载（用当前默认音质再入队一次）"
          aria-label="重新下载"
        >
          <RotateCw class="h-4 w-4" />
        </button>

        <!-- 移除记录按钮 (已完成 / 已被替换 / 失败 / 已停止) -->
        <button
          v-if="task.status === 'success' || task.status === 'replaced' || task.status === 'failed' || task.status === 'stopped'"
          @click.stop="downloadManager.removeTask(task.id)"
          class="download-task__button download-task__button--neutral"
          title="移除记录"
          aria-label="移除记录"
        >
          <Trash2 class="h-4 w-4" />
        </button>
      </div>
    </div>
  </div>

  <ListPager
    ref="pagerEl"
    label="下载任务分页"
    :page="page"
    :page-size="pageSize"
    :sizes="DOWNLOAD_PAGE_SIZES"
    :total="filteredTasks.length"
    class="shrink-0 bg-white px-3 pb-2 sm:px-4"
    @change-page="changePage"
    @change-size="changePageSize"
  />
  </div>

  <!--
    底部状态提示条（2026-11-01 用户）：「下载页增加底部状态提示，并跟随状态切换页面
    （有下载→下载页、有失败→失败页）」。

    放底部不放顶部：顶部已有一行 backendNotice（讲「后台能不能下」，是前置条件），
    再堆一行就两行提示抢位置；这条讲的是**队列此刻在干什么**，属于看一眼就走的状态，
    贴着列表下沿最顺手。

    移动端（同一条需求）：「下载状态单独一行、文字精简、不使用滚动条」——所以：
      · 单独一层、flex 不换行，窄屏只留最关键的几个数字；
      · 文字 truncate（父级 overflow-hidden），横向滚动条永不出现；
      · 不做两套 DOM，只靠断点收字。
  -->
  <!--
    ══ 底部任务状态提示：**弹出的小提示框**，不是常驻条 ══
    2026-11-01（用户）：「底部状态提示是底部任务状态弹的小提示框。不是常驻」——
    所以它不再是贴着列表下沿的一条常驻横条（原来那条会一直占着一行高度），
    而是「任务状态一变就浮出来一下、几秒后自己收起」的浮动小胶囊：
      · 绝对定位贴底居中，不占布局高度（列表高度不再被它吃掉）；
      · 每次状态文案变化才重新弹出并重新计时（见 script 里 watch statusToast）；
      · 带跳转按钮时把倒计时暂停——用户正要点的东西不能自己消失。
  -->
  <!--
    ══ 最近动态：紧凑的一行概况（请求 #3）══

    只回答三个问题，多一个字都不放：
      · 最近一次成功 / 失败是多久前（含「就在刚刚」）；
      · 失败的那几次里有没有还没处理的；
      · 有没有替换发生（同一首歌被新版换掉，或后台音质补强把有损换成无损）。

    数据来源：**本页已有的队列任务**（downloadManager.tasks），外加一次可选的
    `auto-download/records` 读取（只为拿到 trigger=upgrade 的后台音质补强记录，
    好把「替换」讲得准确）。读失败就静默降级，不阻塞队列 ——
    计算规则全在 services/downloadTimeline.js，本组件只负责挑词与配色。

    就这么一行：三段之间只用换行隔开，不再加卡片、不加折叠、不加图标堆叠 ——
    页面上方已经有一排指标卡（全部 / 进行中 / 已暂停 / 失败），这一行只补它们
    说不了的「多久前」，多一个像素都会变成第四块仪表盘。

    放列表上方而不是底部：底部已经有那条会自己收起的 statusToast（讲「下载中 N」），
    两者挨着会互相抢。概况是「翻页时一直想看的信息」，属于贴列表头部的常驻小字。

    时刻一律是**结束时刻**（后端 updatedAt 终态时即结束时刻；自动记录的 at 本来就是
    动作结束那一刻），不是提交时间 —— 请求 #3 的硬要求。
  -->
  <div
    v-if="overviewParts.length"
    class="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 border-b border-[var(--ys-border)] bg-white px-3 py-1.5 text-[11px] text-[var(--ys-text-muted)] sm:px-4"
    aria-live="polite"
  >
    <span class="inline-flex items-center gap-1 font-medium text-[var(--ys-text)]">
      <Clock class="h-3 w-3 shrink-0 text-[var(--ys-text-aux)]" :stroke-width="1.9" />
      最近动态
    </span>
    <!--
      有 act 的段可以点（目前只有「失败」）：点一下把下面的筛选切过去，
      概况从「通知」变成「入口」，不至于让用户对着一个数字干瞪眼。
    -->
    <component
      :is="part.act ? 'button' : 'span'"
      v-for="part in overviewParts"
      :key="part.key"
      :type="part.act ? 'button' : undefined"
      class="inline-flex min-w-0 items-center gap-1 tabular-nums"
      :class="[part.tone || '', part.act ? 'ys-press rounded-[4px] hover:underline' : '']"
      :title="part.title || ''"
      @click="part.act ? (currentFilter = part.act) : undefined"
    >
      <span v-if="part.dot" class="h-1.5 w-1.5 shrink-0 rounded-full" :class="part.dot"></span>
      <span class="truncate">{{ part.text }}</span>
    </component>
  </div>

  <Transition
    enter-active-class="transition duration-200 ease-out"
    enter-from-class="translate-y-2 opacity-0"
    enter-to-class="translate-y-0 opacity-100"
    leave-active-class="transition duration-150 ease-in"
    leave-from-class="translate-y-0 opacity-100"
    leave-to-class="translate-y-2 opacity-0"
  >
    <div
      v-if="statusToast"
      class="pointer-events-none absolute inset-x-0 bottom-3 z-20 flex justify-center px-3"
    >
      <div
        class="pointer-events-auto flex max-w-full items-center gap-2 rounded-full bg-[var(--ys-text)] px-3 py-1.5 text-[11.5px] text-white shadow-[0_4px_16px_rgba(0,0,0,0.18)]"
        @mouseenter="holdStatusToast"
        @mouseleave="resumeStatusToast"
      >
        <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="statusToast.dotClass" />
        <span class="min-w-0 truncate">{{ statusToast.text }}</span>
        <!--
          跳转而不是自动抢筛选：自动切会把用户正看着的「已完成」列表抢走，
          所以给一个明说「点去哪个页」的入口。优先级同样是 下载中 > 失败。
        -->
        <button
          v-if="statusToast.jumpTo"
          type="button"
          class="ys-press shrink-0 rounded-full px-2 py-0.5 text-[11px] font-semibold text-white/90 transition-colors hover:bg-white/15"
          @click="jumpFromToast(statusToast.jumpTo)"
        >{{ statusToast.jumpLabel }}</button>
      </div>
    </div>
  </Transition>

  <!--
    勾选了任务才浮出的操作条：清除选中 / 全选当前筛选。

    ⚠️ 这一条必须留在任何弹窗外面。以前它被写在 `Teleport + v-if` 的弹窗里，
    于是只有在那个弹窗打开时才存在 —— 平时勾了行什么都不浮出来，
    看起来就像「多选失效了」（用户 2026-10-23：「多选框上方增加多选功能……这些都失效了」）。
  -->
  <!--
    2026-10-30 用户：「去掉全选后出现的四个按钮」——
    底部这条浮出条（已选 N + 继续 / 重新下载 / 删除记录 + X）同样是与右上角批量动作
    重复的第二份，一并移除。勾选范围与「取消全选（M）」现在只在「按序号选」那一行，
    动作只保留右上角那一份。
    <SelectionBar> 组件本身继续由 DownloadHub / QualityView 使用，不删。
  -->

</template>

<script setup>
import { ref, computed, onMounted, onUnmounted, watch, onBeforeUnmount, nextTick } from 'vue'
import { downloadManager } from '../services/downloadManager'
import { platformName } from '../services/libraryFields'
import SelectField from './SelectField.vue'
import { backendDownload } from '../services/backendDownload.js'
import { sourceCooling, coolingSourceLabel } from '../services/sourceCooling.js'
import { navigateTo } from '../services/navBus'
import { hlAttr, pendingHighlight } from '../services/rowHighlight.js'
import RangeSelectBar from './RangeSelectBar.vue'
import { pickByIndexes } from '../services/rangeSelect'
import { explainFailure } from '../services/failureBadge'
import {
  terminalTime,
  terminalAgeText,
  replacementAgeText,
  upgradeReplacements,
} from '../services/downloadTimeline.js'
import { fmtLocalDateTime, fmtRelativeTime } from '../services/logTime.js'
import { loadPref, savePref } from '../services/prefs'
import { displayPage, normalizePageSize, clampPage } from '../services/displayPaging'
import ListPager from './ListPager.vue'
import { ok as notifyOk, warn as notifyWarn } from '../services/feedback'
import { SourcesAPI, AutoDownloadAPI } from '../api/client'
import {
  X, RotateCw, Trash2, Check, Folder,
  AlertCircle, Loader2, Music2, Clock, Pause, PlayCircle, Square,
  ListChecks, Eraser, RotateCcw, RefreshCw, Info, Snowflake
} from 'lucide-vue-next'

const props = defineProps({
  activeSource: Object,
  /**
   * 列表区是否按视口封顶（页面用法传 true；抽屉不传 —— 抽屉自身高度有限，
   * `flex-1 min-h-0` 已经能正常滚，再封一层反而会压出空白）。
   * 具体高度由本组件 `<style>` 里的 `.ys-queue-list` 负责，见那里的实测数值。
   */
  bounded: { type: Boolean, default: false },
})

/**
 * 列表区高度：量出来，不写死。
 *
 * 为什么不用 CSS 的 `calc(100dvh - Nrem)`：那个 N 会有任意一个头部布局就失效 ——
 * 窄屏工具栏折行、浏览器外框、飞牛面板内嵌 iframe 都算。用户 2026-11-26 追问
 * 「整页高度是固定值吗」，答案就是不能固定。
 *
 * 算法：可用高度 = 视口高 - 列表顶部 - 分页条高度 - 页面底部留白(-pb-clear)。
 * 列表顶部与分页条高度都是当场量的；页面底部留白读 CSS 变量，播放条/底部标签栏
 * 变化时那个变量也会跟着变，所以这里能一起自适应。
 *
 * 兜底：量不出来（组件还没挂、display:none）时不动 style，退给 `.ys-queue-list` 的
 * `max-height: max(240px, 55dvh)`。
 */
const listEl = ref(null)
const pagerEl = ref(null)
const listStyle = ref(null)
const LIST_MIN = 200

function readPx(name) {
  const raw = getComputedStyle(document.documentElement).getPropertyValue(name).trim()
  const n = parseFloat(raw)
  return Number.isFinite(n) ? n : 0
}

function fitList() {
  const list = listEl.value
  if (!props.bounded || !list || !list.offsetParent) {
    listStyle.value = null
    return
  }
  const rect = list.getBoundingClientRect()
  if (rect.height === 0 && rect.top === 0) {
    listStyle.value = null
    return
  }
  const pagerH = pagerEl.value?.$el?.getBoundingClientRect?.().height || 0
  // 下边界要取「真正滚动的那个祖先」的底边，不是 window.innerHeight ——
  // 页面外面还套着灰框架与圆角卡片，用视口高会多算出几十像素（实测 693 vs 641），
  // 结果就是列表算高了、整页又冒出一点外滚。
  let bottom = window.innerHeight
  let padBottom = readPx('--pb-clear')
  for (let n = list.parentElement; n && n !== document.body; n = n.parentElement) {
    const st = getComputedStyle(n)
    if (/(auto|scroll)/.test(st.overflowY)) {
      bottom = n.getBoundingClientRect().bottom
      // 页面底部留白也必须让出来：PageShell 用 pb-24 / 触屏 .pb-dock（读 --pb-clear），
      // 两套机制并存，所以直接量滚动内容自己的 padding-bottom，别猜。
      const content = n.firstElementChild
      const pb = content ? parseFloat(getComputedStyle(content).paddingBottom) : 0
      if (Number.isFinite(pb) && pb > padBottom) padBottom = pb
      break
    }
  }
  const available = bottom - rect.top - pagerH - padBottom - 12
  listStyle.value = { maxHeight: `${Math.max(LIST_MIN, Math.round(available))}px` }
}

let listObserver = null
let fitTimer = 0
function scheduleFit() {
  clearTimeout(fitTimer)
  fitTimer = setTimeout(fitList, 60)
}

onMounted(() => {
  // 首帧量一次（等布局稳定），之后窗口尺寸 / 内容高度变化都重算。
  requestAnimationFrame(() => {
    fitList()
    window.addEventListener('resize', scheduleFit)
    if (props.bounded && typeof ResizeObserver !== 'undefined') {
      listObserver = new ResizeObserver(scheduleFit)
      if (listEl.value?.parentElement) listObserver.observe(listEl.value.parentElement)
    }
  })
})
onBeforeUnmount(() => {
  clearTimeout(fitTimer)
  window.removeEventListener('resize', scheduleFit)
  listObserver?.disconnect()
  listObserver = null
})
const DOWNLOAD_PAGE_SIZES = [12, 24, 48, 96]
const coolingCount = computed(() => sourceCooling.cooling.value.length)
const coolSoonest = sourceCooling.soonestSec
const coolSoonestLabel = computed(() => `最快 ${coolSoonest.value} 秒`)
const coolingTitle = computed(() => sourceCooling.cooling.value.map(s => `${coolingSourceLabel(s.id)}：${s.remainSec} 秒`).join('；'))
const pageSize = ref(normalizePageSize(loadPref('download_page_size', 24)))
const page = ref(1)

/**
 * 后台能力提示：只在前端**得说话**的时候才显示（正常情况下整行不占位）。
 *
 * 优先级与原状态条一致：接口没有 > 能力不可用 > 请求报错。
 * 「就绪」这件事不再写进界面 —— 队列能显示出来、下载能入队，本身就是就绪的证据，
 * 单独挂一个绿色「就绪」胶囊属于自证清白式的噪音。
 *
 * 挂载即探一次能力、卸载时归还共享轮询的引用计数（原 BackendDownloadPanel 负责的
 * 两件事，组件删了不能丢，否则队列计数只在别处挂着时才准）。
 */
const backendNotice = computed(() => {
  const { available, ready, reason, errorText } = backendDownload
  if (available.value === false) {
    return {
      title: '当前后端版本没有后台下载接口',
      body: `${reason.value || '升级后端后就能用'}；现在点下载会失败，请先升级。`,
    }
  }
  if (ready.value === false) {
    return {
      title: '后台下载当前不可用',
      body: `${reason.value || '后端没有可用的取音渠道'}`,
    }
  }
  if (errorText.value) return { title: '后台状态没取到', body: errorText.value }
  return null
})

// 音源冷却：进页面订阅、离开退订（引用计数在服务里，多页同开也只轮询一次）。
onMounted(() => sourceCooling.start())
onUnmounted(() => sourceCooling.stop())
onMounted(() => backendDownload.start())
onMounted(() => loadSourceOptions())
onUnmounted(() => backendDownload.stop())

/**
 * 2026-10-25 用户：「下载-队列-去掉目录选择。」
 * → 工具栏里那条只读路径条也一起撤了（模板已无引用），落盘目录只在
 *   「系统 → 设置 → 存储目录」修改。原来这里还有个 `const backendDir = backendDownload.backendDir`，
 *   现在模板不用了，留着就是未使用变量，一并删掉。
 */

/**
 * ⚠️ `<script setup>` 里，props 只有**在模板中**才能当裸变量用（编译器会把模板里的
 * `activeSource` 变成 `__props.activeSource`）。普通函数里必须写 `props.activeSource`。
 * 以前 `onQueueMenu` 直接写 `activeSource?.id`，点「全部恢复 / 重试失败」时抛
 * `ReferenceError: activeSource is not defined`，两个按钮就这么死了
 * （用户 2026-10-23：「全部恢复和重试失败等这个页面的。这些都失效了」）。
 * 统一走下面这个取值函数，别再在脚本里裸写。
 */
// 下载设置面板默认折叠，避免一屏挤满控件

/**
 * 队列此刻该「继续」还是「暂停」。
 *
 * 只要队列被暂停、或者有任何一条任务处于暂停态，下一步该做的就是继续；
 * 否则就是暂停队列（有在跑的任务时）。两者都不成立（队列空且没暂停任务）
 * 时仍显示暂停图标并禁用语义更含糊，所以这里退化为「播放」——按下会调
 * resumeAll()，后端无事可做也不会报错。
 */
const queueNeedsResume = computed(
  () => downloadManager.queuePaused.value || downloadManager.pausedCount.value > 0,
)

function onToggleQueue() {
  if (queueNeedsResume.value) downloadManager.resumeAll()
  else downloadManager.pauseAll()
}

/**
 * 队列页工具栏的四个批量动作（2026-10-25 从「⋯」里移出来，见模板注释）。
 *
 * 判定标准不变：这些动作**不需要先勾选**、也不是此刻正在发生的事。
 * 数量为 0 时禁用而不是隐藏 —— 按钮位置固定，用户才不会觉得「少了一项」。
 */
const resumeConfirm = ref(false)
watch(() => [page.value, pageSize.value, props.bounded, resumeConfirm.value], scheduleFit)

const queueActions = computed(() => [
  { id: 'resumeStopped', label: '全部恢复', short: '恢复', icon: RotateCw, disabled: stoppedCount.value + downloadManager.pausedCount.value === 0, hint: '重新排队已停止和已暂停任务，并打开生产者闸门' },
  {
    id: 'retryFailed',
    short: '重试',
    // Issue #8：用户要的是「一键重试」**能看见**。失败时标签直接带数字，
    // 不再只靠悬停提示；同时加 emerald 高亮，与旁边灰按钮区分开。
    label: downloadManager.failedCount.value > 0 ? `重试失败（${downloadManager.failedCount.value}）` : '重试失败',
    icon: RotateCcw,
    highlight: downloadManager.failedCount.value > 0,
    disabled: downloadManager.failedCount.value === 0,
    hint: downloadManager.failedCount.value > 0
      ? `${downloadManager.failedCount.value} 首失败，点一下全部重新排队`
      : '没有失败的任务',
  },
  {
    id: 'redownload',
    short: '重下',
    // 2026-10-30 用户：「右边原来的去掉全选的位置,改为重新下载」。
    // 这里原来是「全选当前」（已移到列表上方的「按序号选」那一行），
    // 空出来的位置放「重新下载」：把已完成的任务用当前音质策略再要一遍，
    // 与「重试失败」语义不重叠（一个补失败，一个换更好的音质重下）。
    label: selectedDoneCount.value > 0 ? `重新下载已完成（${selectedDoneCount.value}）` : '重新下载',
    icon: RefreshCw,
    disabled: selectedDoneCount.value === 0,
    hint: selectedDoneCount.value > 0
      ? `把勾选的 ${selectedDoneCount.value} 首已完成任务用当前音质重新下载（盘上那份不会被更差的覆盖）`
      : '先在左侧勾选已完成的歌曲，再点这里用当前音质重新下载',
  },
  { id: 'stopAll', label: '停止全部', short: '停止', icon: Square, danger: true, disabled: downloadManager.activeCount.value + downloadManager.pausedCount.value === 0, hint: '停掉正在下载与排队中的任务（已完成的不受影响）' },
  {
    id: 'clearRecords',
    // 两步确认（2026-11-26）：第一次点把按钮变成「确定清除 N 条？」并变实心红，
    // 5 秒内再点一次才真清。**不再用 window.confirm** —— 应用在飞牛面板 /
    // 手机 WebView 里以 iframe 运行、没有 allow-modals 时 confirm 会被静默吞掉
    // 直接返回 false，点一下什么都不会发生（用户原话：「清除记录按钮失效了」）。
    label: clearArmed.value ? `确定清除 ${terminalCount.value} 条？` : '清除记录',
    short: clearArmed.value ? '确定' : '清除',
    icon: clearArmed.value ? Check : Eraser,
    danger: !clearArmed.value,
    armed: clearArmed.value,
    disabled: terminalCount.value === 0,
    hint: clearArmed.value
      ? '再点一次就清除（5 秒内有效）'
      : `清除已完成 / 失败 / 已停止的 ${terminalCount.value} 条记录`,
  },
])

/**
 * ⋯ 菜单里的批量动作。
 *
 * 每个动作都要**当场回话**：返回的 hit 是后端真动了几条。以前这里只有异常分支
 * 才提示，正常但「一条都没动」时界面毫无反应 —— 用户就会觉得按钮又失效了
 * （2026-10-24：「下载里的重试失败又失效了吗」）。
 */
async function onQueueMenu(key) {
  try {
    if (key === 'resumeStopped') {
      resumeConfirm.value = true
    } else if (key === 'retryFailed') {
      // Issue #8：用户在问「一键重试好了吗」—— 所以这里必须把结果说清楚，
      // 包括「几首里重试了几首、剩下的为什么没动」，不能只丢一句「已重试 N 首」。
      const before = downloadManager.failedCount.value
      const n = await downloadManager.retryAllFailed()
      if (n > 0) notifyOk(`已把 ${n} 首重新排进队列（原失败 ${before} 首）`)
      else notifyWarn(before > 0 ? `有 ${before} 首失败，但后端一条都没接（稍后再试或看日志）` : '没有失败任务可重试')
    } else if (key === 'stopAll') {
      const n = await downloadManager.stopAll()
      if (n > 0) notifyOk(`已停止 ${n} 首`)
      else notifyWarn('当前没有在跑或排队的任务')
    } else if (key === 'redownload') {
      // 只有勾选了「已完成」的行才有意义：重下用的是当前音质策略，
      // 盘上已有的文件不会被更差的覆盖（后端 force 提交，走同一套判重）。
      const ids = selectedTasks.value.filter(t => t.status === 'success').map(t => t.id)
      if (!ids.length) {
        notifyWarn('先在列表左侧勾选已完成的歌曲，再点「重新下载」')
        return
      }
      const n = await downloadManager.redownloadTasksByIds(ids)
      notifyOk(`已把 ${n || ids.length} 首重新排进队列（原文件不会被删除）`)
    } else if (key === 'clearRecords') {
      await clearAllRecords()
    }
  } catch (e) {
    notifyWarn(`操作失败：${e?.userMessage || e?.message || '后台没有响应'}`)
  }
}

async function confirmResumeStopped() {
  resumeConfirm.value = false
  try {
    const n = await downloadManager.resumeStopped()
    if (n > 0) notifyOk(`已恢复 ${n} 首重新排队`)
    else notifyWarn('没有可恢复的任务，生产者闸门已打开')
  } catch (e) {
    notifyWarn(`操作失败：${e?.userMessage || e?.message || '后台没有响应'}`)
  }
}

/**
 * 失败任务的「指定音源」下拉：只列**已启用**的洛雪脚本。
 * value 用后端给的 script_file（宿主实际文件名，同名源带 id 尾号），
 * label 用音源名字 —— 用户看到的是名字，后端 pin_script 收的是文件名。
 */
const sourceOptions = ref([{ value: '', label: '自动（全部音源）' }])
async function loadSourceOptions() {
  try {
    const res = await SourcesAPI.list()
    const all = res?.sources || res?.data?.sources || []
    const ids = res?.active_source_ids || res?.data?.active_source_ids || []
    const byId = new Map(all.map(s => [s.id, s]))
    const opts = [{ value: '', label: '自动（全部音源）' }]
    for (const id of ids) {
      const s = byId.get(id)
      if (!s?.script_file) continue
      opts.push({ value: s.script_file, label: s.name || s.script_file })
    }
    sourceOptions.value = opts
  } catch (e) {
    // 音源列表读不到时保留「自动」一项，不挡住失败任务本身的显示。
    sourceOptions.value = [{ value: '', label: '自动（全部音源）' }]
  }
}

/** 为单个失败任务指定「只走这个音源」并立即重试；空串 = 回到自动。 */
function onTaskScriptPick(task, script) {
  downloadManager.setTaskScript(task.id, script || '')
}

/** 为单个失败任务指定音质并立即重试（SelectField 直接给出值，不再是 DOM event） */
function onTaskQualityPick(task, quality) {
  if (!quality) return
  downloadManager.setTaskQuality(task.id, quality)
}

// ── 多选与清除记录 ──
//
// 「已结束」= 记录可以清掉的那些。它现在只剩「一键清除记录」这一个用途。
//
// ⚠️ 2026-10-25 #4 修正：它**不再**决定「哪些行能勾」。以前能勾的前提是 isTerminal，
// 于是「下载中 / 后台排队中」的行根本没有勾选框 —— 用户想批量暂停一批正在下的歌，
// 只能一首一首点右侧小按钮，「全选」在那些筛选下永远是灰的（Issue #4）。现在所有行都能勾，
// 批量条按选中行的实际状态给出「暂停选中 / 继续 / 停止选中 / 删除记录」。
function isTerminal(status) {
  // replaced 也在这里：它(#3) 是「当年成功了、盘上现在是更新的版本」，记录同样可以清。
  return status === 'success' || status === 'replaced' || status === 'failed' || status === 'stopped'
}

/** 还没结束的行（排队 / 下载中 / 已暂停）—— 它们能批量暂停、停止。 */
function isActive(status) {
  return status === 'pending' || status === 'downloading' || status === 'paused'
}

/* ══════════════════════════════════════════════════════════════════════
 * 请求 #3：时间一律讲「多久以前」，不讲提交时间。
 * ══════════════════════════════════════════════════════════════════════ */

/**
 * 「现在」的响应式刻度。
 *
 * 相对时间不是静态值：页面开着不动，「3 分钟前」十分钟后还会显示 3 分钟前 ——
 * 那是骗人的。所以每 10 秒推进一次 now，computed 依赖它自然重算。
 *
 * 为什么是 10 秒而不是 1 秒：文案最细只到「刚刚」（一分钟内都算刚刚），
 * 再密就只是空转；10 秒足够让「刚刚 → 1 分钟前」在十几秒内出现。
 * 只在页面可见时才走（见 startClock），后台标签页不烧 CPU。
 */
const nowTick = ref(Date.now())
let nowTimer = 0

function startClock() {
  if (nowTimer) return // 已经在走，别叠第二个定时器
  nowTimer = setInterval(() => {
    if (document.visibilityState === 'hidden') return
    nowTick.value = Date.now()
  }, 10 * 1000)
}
function onVisibilityChange() {
  if (document.visibilityState !== 'hidden') nowTick.value = Date.now()
}
onMounted(() => {
  startClock()
  document.addEventListener('visibilitychange', onVisibilityChange)
  loadReplacementApprox()
})
onBeforeUnmount(() => {
  clearInterval(nowTimer)
  nowTimer = 0
  document.removeEventListener('visibilitychange', onVisibilityChange)
})

/** 精确时刻的唯一写法：与日志页共用 logTime 的格式化，好互相核对。 */
function exactTime(ms) {
  return fmtLocalDateTime(ms) || new Date(ms).toLocaleString('zh-CN')
}

/** 单行任务的时间小字：`成功 3 分钟前`。只对终态任务有话说。 */
function taskAgeText(task) {
  return terminalAgeText(task, { now: nowTick.value }) || ''
}
/** 同一份数据的长表：`成功于 2026-12-11 20:48:31（约 3 分钟前）`。 */
function taskTimeTitle(task) {
  const t = terminalTime(task, { now: nowTick.value })
  if (!t) return ''
  const rel = terminalAgeText(task, { now: nowTick.value }) || ''
  const label = { success: '成功', failed: '失败', stopped: '已停止', replaced: '已替换' }[t.status] || ''
  // 时刻本身走 logTime 的同一套格式化：列表与活动页读到的时间必须长得一样，才好对账。
  const exact = exactTime(t.at)
  return `${label}于 ${exact}${rel ? `（${rel}）` : ''}`
}
/** 被替换的任务：`已被新版替换 · 5 分钟前`（未知时只说被替换，不编时刻）。 */
function taskReplacementAgeText(task) {
  if (task.status !== 'replaced') return ''
  const rep = { at: task.replacedAt || task.endedAt || 0 }
  return replacementAgeText(rep, { now: nowTick.value }) || '已被新版替换'
}

/**
 * 替换常量（来自自动下载记录，可选）。
 *
 * 为什么要在队列页顺带读一次 `auto-download/records`：任务的 replacedAt 只知道
 * 「这首歌什么时候被系统换成新版」，但**换成了什么、是不是后台音质补强**只有
 * 那条自动下载记录知道（trigger=upgrade）。读到了就能说人话，读不到就退化成
 * 「已被新版替换」，绝不因为一个附加信息挂了整个页面 —— 所以全包在 try 里。
 *
 * 一次就够：这是「最近动态」的旁注，不需要跟着队列轮询一起刷。
 */
const replacementApprox = ref(null)
/** 正在读 / 已读过：避免面板一挂重复打请求（同一个组件实例只问一次后端）。 */
let replacementApproxPending = null
function loadReplacementApprox() {
  if (replacementApproxPending) return replacementApproxPending
  replacementApproxPending = (async () => {
    try {
      // 接口回的是 `{ list: [...] }`（见 DownloadHub.loadAutoDownload），
      // 这里对三种形状都容错：数组 / {list} / {data:{list}}。
      const res = await AutoDownloadAPI.records(120)
      const list = Array.isArray(res) ? res : (res?.list || res?.data?.list || [])
      replacementApprox.value = list.length
        ? upgradeReplacements(list, { now: Date.now() })
        : null
    } catch {
      // 后端版本没有这个接口 / 断网 / 被网关拦：都只是少了「替换」这一段的精确出处，
      // 队列本身照常。所以**不冒错误 toast**，静默退化成「已被新版替换」。
      replacementApprox.value = null
    }
    return replacementApprox.value
  })()
  return replacementApproxPending
}

/**
 * 「最近动态」这一行由哪几段组成 —— 每段都必须**信息独立**，多一段都是噪音。
 *
 * 顺序按「用户此刻最想知道」排：成功 / 失败在最前（那是这一屏的主体），
 * 替换放后面（它是补充说明，不是主事件）。
 * 一段都凑不出来时整行不渲染（v-if 在模板上）—— 空队列的页面挂一行
 * 「最近动态：暂无」纯属占地方。
 */
const overviewParts = computed(() => {
  const now = nowTick.value
  const list = downloadManager.tasks.value
  const parts = []
  const succeeded = list.filter(t => t.status === 'success')
  const failed = list.filter(t => t.status === 'failed')
  const replacedOnly = list.filter(t => t.status === 'replaced')

  // 成功：讲「最近一次成功」+ 累计条数。成功不需要催促，所以只用中性墨色 + 绿点。
  if (succeeded.length) {
    const newest = newestTerminal(succeeded, now)
    parts.push({
      key: 'success',
      dot: 'bg-emerald-500',
      tone: 'text-emerald-700',
      text: newest ? `最近一次成功 ${newest.age}（共 ${succeeded.length}）` : `成功 ${succeeded.length} 首`,
      title: newest?.at ? `最近成功于 ${exactTime(newest.at)}` : '',
    })
  }

  // 失败：讲最近一次失败是「多久前」+ 还压着几条待处理。红色圆点 + 红字只给这一段：
  // 它是这一行里唯一一个「需要你现在做点什么」的信息，颜色留给它才有效。
  if (failed.length) {
    const newest = newestTerminal(failed, now)
    parts.push({
      key: 'failed',
      act: 'failed',
      dot: 'bg-red-500',
      tone: 'text-red-700',
      text: newest ? `最近一次失败 ${newest.age}（未处理 ${failed.length}）` : `失败 ${failed.length} 首`,
      // 失败点一下直接筛到失败那批：概况行是给人「看一眼就动手」的，
      // 只报数字不给入口，用户还得自己去上面的筛选条里再点一次。
      title: newest?.at ? `最近失败于 ${exactTime(newest.at)} · 点击只看失败` : '点击只看失败',
    })
  }

  // 替换：队列里被换上更好版本的任务 + 自动下载里 trigger=upgrade 的补强记录。
  // 两者常常是同一批事（后台补强 → 队列里那条成功任务被标为 replaced），
  // 所以只取较大的那个数报一次，不重复念。
  const approx = replacementApprox.value
  // 自动记录读得慢（或者根本没读）时，本地被替换的任务先顶上：宁可先说「替换 1 首」，
  // 也不要等一次网络往返回来才出现这一行。
  const replacedCount = Math.max(replacedOnly.length, approx?.count || 0)
  if (replacedCount > 0) {
    const newestQueue = newestTerminal(replacedOnly, now, t => t.replacedAt || t.endedAt)
    // 取「最近的一次替换」：本地队列和自动记录各给一个最近时刻，谁更近用谁。
    const lastAt = Math.max(newestQueue?.at || 0, approx?.lastAt || 0)
    const lastAge = lastAt ? Math.max(0, Math.round((now - lastAt) / 1000)) : Infinity
    parts.push({
      key: 'replaced',
      dot: 'bg-sky-500',
      tone: 'text-sky-700',
      text: Number.isFinite(lastAge)
        ? `最近一次替换 ${fmtRelativeTime(now - lastAge * 1000, now)}（共 ${replacedCount}）`
        : `已替换 ${replacedCount} 首`,
      title: '同一首歌后来下载到了更好的音质或更新的版本，盘上已换成新的一份',
    })
  }

  return parts
})

/** 在一批终态任务里找结束得最晚的那条，并算好它的相对年龄（秒）。 */
function newestTerminal(tasks, now, pickAt) {
  let best = null
  for (const t of tasks) {
    const at = pickAt ? pickAt(t) : (terminalTime(t, { now })?.at || 0)
    if (!at) continue
    if (!best || at > best.at) best = { at }
  }
  if (!best) return null
  const ageSec = Math.max(0, Math.round((now - best.at) / 1000))
  // 相对文案走 logTime 的共享 helper（一分钟内统一说「刚刚」），
  // 与任务行、自动记录页同一口径，同一件事不会在三个地方三种写法。
  return { at: best.at, ageSec, age: fmtRelativeTime(best.at, now) }
}

/** 勾选的 id。用 Set 而不是数组：勾/取消是 O(1)，且天然去重。 */
const selected = ref(new Set())
const selectedIds = computed(() => Array.from(selected.value))
/** 当前筛选下所有行 —— 「全选」圈的就是这一批（Issue #4：以前只圈已结束的，等于没用）。 */
const allSelected = computed(() =>
  filteredTasks.value.length > 0 && filteredTasks.value.every(t => selected.value.has(t.id)))
/** 全部任务里已结束的条数（决定「一键清除记录」显不显示 —— 没有可清的就不摆按钮） */
const terminalCount = computed(() => downloadManager.tasks.value.filter(t => isTerminal(t.status)).length)

/**
 * 「清除记录」的两步确认状态（2026-11-26）。
 *
 * 为什么不用 `window.confirm`（原实现的写法，也是「按钮失效」的真正原因）：
 * 应用在飞牛面板 / 手机 WebView 里是**以 iframe 运行**的，宿主不给 allow-modals 时
 * 浏览器会把 `confirm()` 静默吞掉并直接返回 false —— 用户点一下，界面毫无反应，
 * 看起来就像按钮坏了。同一台机器上 PushManager 的「一键清除」在 v2.37.1 就踩过一次
 * 完全一样的坑，那边也是改成就地两步。
 *
 * 口径：第一次点只是「武装」（按钮变实心红 + 文案变成「确定清除 N 条？」），
 * 5 秒内第二次点才真清；超时或点到别处自动解除，避免红色按钮一直挂着危危险险。
 */
const clearArmed = ref(false)
let clearArmTimer = 0
function armClear() {
  clearArmed.value = true
  clearTimeout(clearArmTimer)
  clearArmTimer = setTimeout(() => { clearArmed.value = false }, 5000)
}
function disarmClear() {
  clearArmed.value = false
  clearTimeout(clearArmTimer)
}
onBeforeUnmount(() => clearTimeout(clearArmTimer))

function toggleSelect(id) {
  const next = new Set(selected.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  selected.value = next
}

function toggleSelectAll() {
  selected.value = allSelected.value
    ? new Set()
    : new Set(filteredTasks.value.map(t => t.id))
}

/**
 * 按序号区间勾选（2026-10-23 新增，解析规则见 services/rangeSelect.js）。
 *
 * 语义是**替换**：一次输入 = 一次把「我要的这些行」说清楚（`1-10,80` 一次就能填完），
 * 而不是往已有选择上叠加 —— 叠加的话用户填完 100 再填 11-200，会得到 1-200，
 * 而他想要的其实是「只有 11-200」。想清空重来用右侧「清空选择」。
 *
 * 2026-10-25 #4：**所有行都能勾了**（以前只圈已结束的，正在下的圈不上）。
 * 所以这里不再需要「摘掉不可勾的那些」，也不再需要那句「另有 N 行不能勾」的提示。
 */
function onRangeApply(indexes) {
  const rows = pickByIndexes(filteredTasks.value, indexes)
  if (!rows.length) {
    notifyWarn('没有命中任何行（序号从 1 开始，数的是当前筛选下可见的行）')
    return
  }
  selected.value = new Set(rows.map(t => t.id))
  notifyOk(`已选中 ${rows.length} 行`)
}

async function clearSelected() {
  const n = selectedIds.value.length
  await downloadManager.removeTasks(selectedIds.value)
  selected.value = new Set()
  notifyOk(`已从队列移除 ${n} 条记录（NAS 上的文件未删除）`)
}

/**
 * 勾选后浮出的操作条：「按序号选」框住的这一段，用户接下来想干什么。
 *
 * 只有真的存在可做的事才摆按钮（失败数为 0 就不给「重试选中」），
 * 否则用户点下去得到一个「0 首」的提示，会以为功能又坏了 ——
 * 这个页面刚因为按钮点了没反应被投诉过一次。
 */
const selectedTasks = computed(() => downloadManager.tasks.value.filter(t => selected.value.has(t.id)))
const selectedFailedCount = computed(() => selectedTasks.value.filter(t => t.status === 'failed').length)
const selectedResumableCount = computed(() =>
  selectedTasks.value.filter(t => t.status === 'stopped' || t.status === 'paused').length)

const selectedDoneCount = computed(() => selectedTasks.value.filter(t => t.status === 'success').length)
const selectedRetryableCount = computed(() => selectedFailedCount.value + selectedDoneCount.value)
/** 选中里「还在队列中、能暂停/停止」的条数（Issue #4：以前这些行勾不上，也就没有批量暂停）。 */
const selectedActiveCount = computed(() => selectedTasks.value.filter(t => isActive(t.status)).length)

const selectionActions = computed(() => {
  const acts = []
  // 批量暂停放在最前：Issue #4 里用户真正的需求就是「一次暂停一批正在下的」。
  // 后端 pause 带 ids 时只动这几条，不影响整队开关。
  if (selectedActiveCount.value > 0) {
    acts.push({
      key: 'pause',
      label: `暂停选中（${selectedActiveCount.value}）`,
      icon: Pause,
      hint: '把选中的排队中 / 下载中 / 已暂停任务暂停（已暂停的保持不动）',
    })
  }
  // 「继续」覆盖在跑之外的一切（失败要重试、停止要恢复），所以它是第一条
  if (selectedRetryableCount.value > 0 || selectedResumableCount.value > 0) {
    acts.push({
      key: 'continue',
      label: '继续',
      icon: PlayCircle,
      hint: '选中的任务重新排队：失败的会重试、停止/暂停的会接着下',
    })
  }
  if (selectedDoneCount.value > 0) {
    acts.push({
      key: 'redownload',
      label: `重新下载（${selectedDoneCount.value}）`,
      icon: RotateCw,
      // 这条的用处是把「当初只拿到 128k」的那批用当前策略再要一遍
      hint: '把选中的已完成任务重新下一次（盘上那份不会被更差的覆盖）',
    })
  }
  if (selectedActiveCount.value > 0) {
    acts.push({
      key: 'stop',
      label: `停止选中（${selectedActiveCount.value}）`,
      icon: Square,
      danger: true,
      hint: '停掉选中的排队中 / 下载中 / 已暂停任务（已完成的不受影响）',
    })
  }
  // 全选口径 2026-10-25 改：圈「当前筛选下的全部行」，不只是已结束的。
  // ⚠️ 2026-10-29：这条从**这里**移到列表上方的 RangeSelectBar 里了
  // （用户：「全选当前的功能,移到下方,替换按序号选的文字」）。
  // 这里保留 'all' 这个 key 的分发分支（runSelectionAction 里仍然认它），
  // 只是不再在这个数组里生成按钮 —— 否则上方又会多出一颗重复的全选。
  acts.push({ key: 'clear', label: `删除记录（${selectedIds.value.length}）`, icon: Trash2, danger: true, hint: '只从队列里移除记录，不删 NAS 上的文件' })
  return acts
})

/**
 * 没勾选时那一行只摆「删除记录…」这类**需要先勾选才有意义**的动作 —— 现在它是空的。
 *
 * ⚠️ 2026-10-29：原来这里只摆一个「全选当前（N）」，现已移到列表上方的 RangeSelectBar
 * 右侧（用户要求「移到下方」）。返回空数组而不是删掉这个 computed，
 * 是因为模板里 `idleActions` 仍被引用（`selectedIds.length ? selectionActions : idleActions`），
 * 删了要连锁改模板；留一个空数组语义更清楚：没勾选时顶部这一行**不该有任何按钮**。
 * vite build 会 tree-shake 掉未使用的变量，但这里它**是**被模板用的，不会误删。
 */
const idleActions = computed(() => [])

async function onSelectionAction(key) {
  try {
    await runSelectionAction(key)
  } catch (e) {
    notifyWarn(`操作失败：${e?.userMessage || e?.message || '后台没有响应'}`)
  }
}

async function runSelectionAction(key) {
  if (key === 'clear') return clearSelected()
  if (key === 'all') return toggleSelectAll()
  if (key === 'pause') {
    const ids = selectedTasks.value.filter(t => t.status === 'pending' || t.status === 'downloading').map(t => t.id)
    if (!ids.length) {
      notifyWarn('选中的任务里没有正在下载或排队中的（已暂停的保持不动）')
      return
    }
    const n = await downloadManager.pauseTasksByIds(ids)
    notifyOk(n > 0 ? `已暂停 ${n} 首` : '没有可暂停的任务')
    return
  }
  if (key === 'stop') {
    const ids = selectedTasks.value.filter(t => isActive(t.status)).map(t => t.id)
    if (!ids.length) {
      notifyWarn('选中的任务里没有可停止的（已完成 / 失败 / 已停止的不受影响）')
      return
    }
    const n = await downloadManager.stopTasksByIds(ids)
    selected.value = new Set()
    notifyOk(n > 0 ? `已停止 ${n} 首` : '没有可停止的任务')
    return
  }
  if (key === 'continue') {
    // 一个「继续」把两档都管了：失败的要重试、停止/暂停的要接着下。
    // 用户勾了一段按「继续」，不该还要先分辨哪几行当初是被停掉的。
    const retried = await downloadManager.retryTasksByIds(selectedIds.value)
    const resumed = await downloadManager.resumeTasksByIds(selectedIds.value)
    selected.value = new Set()
    const n = (retried || 0) + (resumed || 0)
    if (n > 0) notifyOk(`已重新排队 ${n} 首${retried && resumed ? `（重试 ${retried}、恢复 ${resumed}）` : ''}`)
    else notifyWarn('选中的行里没有可继续的任务（已完成的请用「重新下载」）')
    return
  }
  if (key === 'redownload') {
    const n = await downloadManager.redownloadTasksByIds(selectedIds.value)
    selected.value = new Set()
    if (n > 0) notifyOk(`已把 ${n} 首重新排进队列`)
    else notifyWarn('选中的行里没有已完成的任务')
  }
}

/**
 * 一键清除记录。**两步确认**（2026-11-26）：第一次点只武装，第二次才真清。
 *
 * 清记录不可撤销，而它与「清除选中」挨着放，误点一下就全没了 —— 确认是**界面**的责任
 * （service 只管做）。但确认**不能**用 `window.confirm`：飞牛面板 / 手机 WebView 里
 * 应用跑在 iframe 中，没有 allow-modals 时它会被静默吞掉并直接返回 false，
 * 点一下界面毫无反应 —— 用户看到的就是「清除记录按钮失效了」（原话）。
 */
async function clearAllRecords() {
  const n = terminalCount.value
  if (!n) return
  if (!clearArmed.value) {
    armClear()
    return
  }
  disarmClear()
  await downloadManager.clearRecords()
  selected.value = new Set()
  notifyOk(`已清除 ${n} 条记录`)
}

const currentFilter = ref('all') // 'all' | 'downloading' | 'paused' | 'completed' | 'failed'

/**
 * 底部任务状态提示的内容（2026-11-01 用户要的「底部状态提示 + 跟随状态切页」）。
 *
 * 口径：
 *   · 有在下的 → 先说「下载中 N」（最重要，用户想看进度）；
 *   · 有失败的 → 再说「失败 M」，并给一个「去失败页」的入口（用户原话
 *     「有失败→失败页」）；下载中也失败时，**下载中优先**，失败只作为后半句；
 *   · 只有已完成 → 一行「已完成 K」。
 * 全空（没有任何任务）时不出提示。
 *
 * 2026-11-01（用户）：「底部状态提示是底部任务状态弹的小提示框。不是常驻」——
 * 所以这里只负责算出**内容**，由下面的 statusToast 状态机决定什么时候浮出来、
 * 几秒后收起（见 watch(statusSummary)）。**不自动改 currentFilter**：自动切会把
 * 用户正在看的列表抢走（看「已完成」时突然跳去「失败」，比没有提示更烦）。
 */
const statusSummary = computed(() => {
  const tasks = downloadManager.tasks.value
  const active = tasks.filter(t => t.status === 'pending' || t.status === 'downloading').length
  const failed = tasks.filter(t => t.status === 'failed').length
  const done = tasks.filter(t => t.status === 'success' || t.status === 'replaced').length
  const parts = []
  if (active) parts.push(`下载中 ${active}`)
  if (failed) parts.push(`失败 ${failed}`)
  if (!active && done) parts.push(`已完成 ${done}`)

  let jumpTo = ''
  let jumpLabel = ''
  if (active) {
    jumpTo = 'downloading'
    jumpLabel = '去看下载'
  } else if (failed) {
    jumpTo = 'failed'
    jumpLabel = '去处理失败'
  }

  return {
    hasAnything: parts.length > 0,
    text: parts.join(' · ') || '',
    dotClass: active
      ? 'bg-[var(--ys-accent)]'
      : (failed ? 'bg-rose-500' : 'bg-[#22c55e]'),
    jumpTo,
    jumpLabel,
  }
})

/**
 * 底部小提示框的状态机（2026-11-01 用户：「底部任务状态弹的小提示框。不是常驻」）。
 *
 * 规则：
 *   · 文案（`statusSummary.text`）**变了**才弹出，并重新计时 —— 同一个数字不重复弹，
 *     不然队列一直在跑时会每隔几秒闪一下，很吵；
 *   · `STATUS_TOAST_MS` 后自动收起；鼠标停在上面时暂停倒计时（`holdStatusToast`），
 *     移开继续（`resumeStatusToast`）—— 用户正要点跳转时它不能自己消失；
 *   · 没有任何任务（`hasAnything` false）时立刻收起。
 */
const STATUS_TOAST_MS = 4000
const statusToast = ref(null)
let toastTimer = null
let toastRemain = STATUS_TOAST_MS
let toastStartedAt = 0

function clearToastTimer() {
  if (toastTimer) {
    clearTimeout(toastTimer)
    toastTimer = null
  }
}

function armToastTimer(ms) {
  clearToastTimer()
  toastRemain = ms
  toastStartedAt = Date.now()
  toastTimer = setTimeout(() => {
    toastTimer = null
    statusToast.value = null
  }, ms)
}

function holdStatusToast() {
  if (!statusToast.value || !toastTimer) return
  const elapsed = Date.now() - toastStartedAt
  toastRemain = Math.max(600, toastRemain - elapsed)
  clearToastTimer()
}

function resumeStatusToast() {
  if (!statusToast.value) return
  armToastTimer(toastRemain)
}

function jumpFromToast(filter) {
  if (!filter) return
  currentFilter.value = filter
  statusToast.value = null
  clearToastTimer()
}

watch(
  () => statusSummary.value,
  (s) => {
    if (!s.hasAnything) {
      statusToast.value = null
      clearToastTimer()
      return
    }
    if (statusToast.value && statusToast.value.text === s.text) return
    statusToast.value = { ...s }
    armToastTimer(STATUS_TOAST_MS)
  },
  { immediate: true, deep: false }
)

onBeforeUnmount(() => clearToastTimer())

/**
 * 筛选分段。
 * `short` 是移动端用的 2 字名（2026-11-01 用户：「移动端……可以精简文字以便在一行里
 * 显示完，不用拖动条」）——6 个 2 字标签 + 无计数，390px 宽也能一行放下。
 */
const filterTabs = computed(() => [
  { id: 'all', name: '全部', short: '全部', count: downloadManager.totalCount.value },
  { id: 'downloading', name: '下载中', short: '下载', count: downloadManager.activeCount.value },
  { id: 'paused', name: '已暂停', short: '暂停', count: downloadManager.pausedCount.value },
  { id: 'stopped', name: '已停止', short: '停止', count: stoppedCount.value },
  // 已完成 = 成功 + 已被替换（downloadManager.completedCount 的口径，见那里的注释）
  { id: 'completed', name: '已完成', short: '完成', count: downloadManager.completedCount.value },
  { id: 'failed', name: '失败', short: '失败', count: downloadManager.failedCount.value },
])

const stoppedCount = computed(() =>
  downloadManager.tasks.value.filter(t => t.status === 'stopped').length
)

const currentFilterName = computed(() => {
  const match = filterTabs.value.find(t => t.id === currentFilter.value)
  return match ? match.name : ''
})

/**
 * 失败列表里去重（2026-11-01 用户：「失败里怎么出现多个同一首歌曲」）。
 *
 * 真话：后端队列按 `client_id` 去重，**同一首歌确实只会有一条**（见
 * backenddl.Queue.Submit）。界面上出现「好几首一样的」，是同一个平台同一首歌
 * 被**不同来源**分别提交过：订阅行自动补下载用 `mon:<订阅id>:...` 当 client_id，
 * 用户手动下载用 `dl-...`，重试又是另一次提交 —— client_id 各不相同，后端就不算
 * 重复，界面上自然排成多行同一个歌名 + 歌手。
 *
 * 失败段按「歌名+歌手」收成一行（保留**最新那条**，其余计数），这样一眼看得出
 * 是「同一首失败了好几次」而不是「这里有一堆不同的坏歌」。只在 failed 筛选下做，
 * 「全部」段仍按原样逐条列出（那里能看到每一条的真实身份和错误）。
 */
function dedupeBySong(list) {
  const seen = new Map()
  for (const t of list) {
    const s = t.song || {}
    const key = `${(s.singer || '').trim()}||${(s.name || t.name || '').trim()}` || t.id
    const hit = seen.get(key)
    if (!hit) {
      seen.set(key, { task: t, dup: 0 })
    } else {
      // list 已按更新时间倒序，第一条就是最近更新的一条
      hit.dup += 1
    }
  }
  return [...seen.values()].map(({ task, dup }) => (dup ? { ...task, dupCount: dup + 1 } : task))
}

// ── 正在下载行的「渠道 / 进度 / 预计时间」显示辅助（2026-11-26） ──
function fmtBytes(n) {
  const v = Number(n) || 0
  if (v < 1024) return `${v} B`
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(0)} KB`
  if (v < 1024 * 1024 * 1024) return `${(v / 1024 / 1024).toFixed(1)} MB`
  return `${(v / 1024 / 1024 / 1024).toFixed(2)} GB`
}

// 后端上报的源 id：原生 wy/tx/kg/kw、洛雪 lx:<src>、外挂池 mg/bi/bq…
// 洛雪要带出来是哪个脚本源 —— 只说「洛雪」等于什么也没说，用户排障时
// 想知道的是「哪个脚本在拖后腿」。
function sourceLabelOf(id) {
  if (!id) return ''
  if (id.startsWith('lx:')) {
    const src = id.slice(3)
    return `洛雪 · ${platformName(src) || src.toUpperCase()}`
  }
  return platformName(id) || id.toUpperCase()
}

// 已保存文件的扩展名描述容器，请求音质仍单独显示。
function taskFormat(task) {
  const extension = task.path?.match(/\.([a-z0-9]+)$/i)?.[1]
  return (task.actualFormat || extension || '').toUpperCase()
}

function activeChannel(task) {
  const src = task?.progress?.source
  if (src) return sourceLabelOf(src)
  // 还没有进度上报时退回「已解析出的音源」（成功后才有的字段），
  // 拿不到就是空 —— 不要编一个平台名出来。
  return task?.resolvedSource ? platformName(task.resolvedSource) : ''
}

function progressPercent(task) {
  const p = task?.progress
  if (!p || !p.total) return null
  const pct = p.percent || Math.round((p.done / p.total) * 100)
  return Math.max(0, Math.min(100, Math.round(pct)))
}

function downloadedText(task) {
  const p = task?.progress
  if (!p || !p.done) return ''
  return p.total ? `${fmtBytes(p.done)} / ${fmtBytes(p.total)}` : fmtBytes(p.done)
}

function speedText(task) {
  const s = Number(task?.progress?.speedBps || 0)
  return s > 0 ? `${fmtBytes(s)}/s` : ''
}

function etaText(task) {
  const sec = Number(task?.progress?.etaSec || 0)
  if (!(sec > 0)) return ''
  if (sec < 60) return `${sec} 秒`
  const m = Math.floor(sec / 60)
  const rest = sec % 60
  if (m < 60) return rest ? `${m} 分 ${rest} 秒` : `${m} 分`
  return `${Math.floor(m / 60)} 小时 ${m % 60} 分`
}

const filteredTasks = computed(() => {
  const list = downloadManager.tasks.value
  // downloadManager 的展示对象尚未暴露 updatedAt，按同一 clientId 对照后台快照。
  const updatedAtById = new Map(backendDownload.items.value.map(item => {
    const time = Number(item.updatedAt) || 0
    return [item.clientId || item.id, time && time < 1e12 ? time * 1000 : time]
  }))
  // 2026-11-26 用户口径：「按下载顺序排列——正在下载的排在最前，下一首待下载的
  // 紧随其后，其余按顺序依次排列。」
  //
  // 于是从「纯按加入时间倒序」改成**先按状态分组、组内按执行顺序**：
  //   downloading（正在下）→ pending（按 queue_pos 升序，1 = 下一个被领走的）
  //   → paused（被单独暂停的，仍排在队里但不会动）→ 终态（success/failed/stopped，
  //   这些已经不在执行序列里了，按完成时间/加入时间倒序，新的在上）。
  // queue_pos 由后端 List() 现算，前端不猜 —— 猜错就会出现「显示下一个是 A，
  // 实际先下 B」。
  // replaced 与 success/failed/stopped 同为终态：它也是「已经结束了的那批」之一。
  const RANK = { downloading: 0, pending: 1, paused: 2, stopped: 3, failed: 3, success: 3, replaced: 3 }
  const order = list.map((t, i) => ({ t, i }))
    .sort((a, b) => {
      const ra = RANK[a.t.status] ?? 9
      const rb = RANK[b.t.status] ?? 9
      if (ra !== rb) return ra - rb
      if (ra === 1) {
        // 排队中的：严格按执行顺序。拿不到 queue_pos（老后端/占位任务）的排最后。
        const pa = a.t.queuePos || Number.MAX_SAFE_INTEGER
        const pb = b.t.queuePos || Number.MAX_SAFE_INTEGER
        if (pa !== pb) return pa - pb
      } else if (ra === 0) {
        // 正在下的理论上只有一条；真有多条（并发）时先跑完的是最旧的。
        const da = a.t.addedAt || 0
        const db = b.t.addedAt || 0
        if (da !== db) return da - db
      } else {
        // 暂停按加入时间，终态按更新时间，旧数据回退加入时间。
        const da = (ra === 3 ? updatedAtById.get(a.t.id) : 0) || a.t.addedAt || 0
        const db = (rb === 3 ? updatedAtById.get(b.t.id) : 0) || b.t.addedAt || 0
        if (da !== db) return db - da
      }
      return a.i - b.i
    })
    .map((x) => x.t)
  if (currentFilter.value === 'downloading') {
    return order.filter(t => t.status === 'pending' || t.status === 'downloading')
  }
  if (currentFilter.value === 'paused') {
    return order.filter(t => t.status === 'paused')
  }
  if (currentFilter.value === 'stopped') {
    return order.filter(t => t.status === 'stopped')
  }
  if (currentFilter.value === 'completed') {
    // 已被替换的也算「已完成」：它确实下成功了，只是盘上后来是更新的版本（#3）。
    return order.filter(t => t.status === 'success' || t.status === 'replaced')
  }
  if (currentFilter.value === 'failed') {
    return dedupeBySong(order.filter(t => t.status === 'failed'))
  }
  return order
})

const pagedTasks = computed(() => displayPage(filteredTasks.value, page.value, pageSize.value))

function changePage(nextPage) {
  page.value = clampPage(nextPage, filteredTasks.value.length, pageSize.value)
}

function changePageSize(nextSize) {
  const next = Number(nextSize)
  if (!DOWNLOAD_PAGE_SIZES.includes(next)) return
  pageSize.value = next
  savePref('download_page_size', next)
  page.value = 1
}

watch(currentFilter, () => {
  page.value = 1
})

watch([() => filteredTasks.value.length, pageSize], () => {
  page.value = clampPage(page.value, filteredTasks.value.length, pageSize.value)
})

/**
 * 从控制台「近期活动」跳过来时（见 services/rowHighlight.js），先保证**那一条**
 * 在当前筛选 + 当前页里 —— 否则跳过来只闪一下整块列表，用户会以为没生效。
 * 筛选挡着就切回「全部」，再翻到它所在的那一页。
 */
function revealTaskRow(key) {
  const same = (t) => String(t._backendId || t.id) === String(key)
  if (currentFilter.value !== 'all' && !filteredTasks.value.some(same)) currentFilter.value = 'all'
  nextTick(() => {
    const idx = filteredTasks.value.findIndex(same)
    if (idx < 0) return
    const next = Math.floor(idx / pageSize.value) + 1
    if (next !== page.value) page.value = clampPage(next, filteredTasks.value.length, pageSize.value)
  })
}

watch(() => pendingHighlight.value && pendingHighlight.value.token, () => {
  const req = pendingHighlight.value
  if (!req || req.kind !== 'dl' || req.section) return
  revealTaskRow(req.key)
})
</script>

<style scoped>
/* 依据内容区而非视口切换，侧栏与抽屉中也保留足够空间。 */
.ys-download-toolbar { container-type: inline-size; }
.download-task-list { container: download-tasks / inline-size; }
.download-task {
  display: grid;
  grid-template: "song actions" auto "details details" auto / minmax(0, 1fr) auto;
  align-items: center;
  gap: 10px 12px;
}
.download-task__song { grid-area: song; }
.download-task__details {
  grid-area: details;
  border-top: 1px solid var(--ys-border);
  padding-top: 8px;
}
.download-task__actions { grid-area: actions; justify-self: end; }
.download-task__pill {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border-radius: 999px;
  background: var(--ys-surface-hover);
  padding: 3px 8px;
  color: var(--ys-text-muted);
  white-space: nowrap;
}
.download-task__pill b { color: var(--ys-text); font-weight: 600; }
/* 失败那只时间胶囊单独一点色：失败是这一屏里唯一需要「马上被看见」的终态。 */
.download-task__pill--fail {
  background: rgba(239, 68, 68, 0.08);
  color: #b91c1c;
}
.download-task__button {
  display: grid;
  width: 34px;
  height: 34px;
  place-items: center;
  border: 1px solid transparent;
  border-radius: 9px;
  transition: background-color 150ms, color 150ms;
}
.download-task__button--neutral {
  border-color: var(--ys-border);
  background: var(--ys-surface-sunken);
  color: var(--ys-text-muted);
}
.download-task__button--neutral:hover {
  background: var(--ys-surface-hover);
  color: var(--ys-text);
}
@container download-tasks (min-width: 620px) {
  .download-task {
    grid-template: "song details actions" auto / minmax(0, 1.1fr) minmax(0, 1fr) auto;
    align-items: stretch;
    column-gap: 14px;
  }
  .download-task__details,
  .download-task__actions {
    align-content: center;
    border-top: 0;
    border-left: 1px solid var(--ys-border);
    padding: 0 0 0 14px;
  }
  .download-task__actions { min-width: 90px; justify-content: flex-end; }
}

/*
  页面用法（bounded）下，列表区按视口封顶，让「列表自己滚」这件事真的成立。

  2026-11-26 实测（1280×813）：不封顶时 23 条任务把卡片撑到 2944px，滚的是整页
  3064px，分页条与工具条被顶到最下面 —— 用户原话「列表太长了，看不到底部」。

  高度口径（2026-11-26 第二次修正，用户追问「整页高度是固定值吗」）：
  原来写的是 calc(100dvh - 21.25rem) —— 那个 21.25rem 是照着某一刻的头部开销
  量出来的**魔法数**，窗口一变（窄屏折行、浏览器外框、飞牛面板内嵌）就对不上：
  要么列表被压得太矮、要么整页仍外滚，底部照旧看不见。

  现在改成纯按视口比例取，不再依赖任何「头部开销」常量：
    62dvh  —— 列表最多占窗口高度的 62%，剩下的 38% 天然留给工具栏 / 分页条 /
              底部播放条与标签栏，窗口多高都成立；
    44rem  —— 大屏上限，避免 4K 下一条任务占满整屏；
    240px  —— 兜底：横放手机 / 小窗口里宁可内滚，也不要把列表压成一条缝。
  用 dvh 不用 vh：手机浏览器地址栏收起时 vh 取最大视口，底部会被切掉一截。
*/
/* 兜底：JS 没算出来（首帧、SSR）时按视口比例先给一个，别让列表撑破页面。 */
.ys-queue-list { max-height: max(240px, 55dvh); }
.ys-download-action { min-width: 32px; min-height: 32px; }
.ys-download-action__full,
.ys-download-action__short { display: none; }
@container (min-width: 420px) {
  .ys-download-action__short { display: inline; }
}
@container (min-width: 760px) {
  .ys-download-action { gap: 6px; }
  .ys-download-action__short { display: none; }
  .ys-download-action__full { display: inline; }
}
</style>
