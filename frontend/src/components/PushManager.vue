<template>
  <PageShell>
    <template #title-extra>
      <span class="rounded-full border border-emerald-200 bg-emerald-50 px-2 py-0.5 font-mono text-[10px] text-emerald-600">
        订阅 · 追新 · 推送
      </span>
    </template>

    <template #actions>
      <button
        @click="onRefresh"
        :disabled="reloading"
        class="rounded-[8px] border border-[var(--ys-border)] bg-white px-3.5 py-2 text-xs font-medium text-[var(--ys-text-muted)] transition-colors hover:bg-black/[0.03] hover:text-[var(--ys-text)] disabled:opacity-50"
      >{{ reloading ? '刷新中…' : '刷新' }}</button>
    </template>

    <template #metrics>
      <div v-if="metrics.length" class="grid grid-cols-2 gap-3 md:grid-cols-4">
        <div
          v-for="m in metrics"
          :key="m.label"
          class="rounded-[var(--ys-radius-card)] border border-[var(--ys-border)] bg-white px-[18px] py-4"
        >
          <!-- 指标卡：标签在上（带一颗状态点表示倾向），数字在下且一律墨色 ——
               彩色大数字一排下来像仪表盘，Apple 的做法是「数字说事实，颜色只提示」。 -->
          <span class="flex items-center gap-1.5 text-[11px] font-medium text-[var(--ys-text-muted)]">
            <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="m.dot"></span>
            {{ m.label }}
          </span>
          <b class="mt-1.5 block text-[26px] font-semibold tracking-[-0.02em] tabular-nums text-[var(--ys-text)]">{{ m.value }}</b>
        </div>
      </div>
    </template>

        <!--
          一个来源 = 一行订阅，两个能力位（下载到本地曲库 / 同步到飞牛歌单）。

          底层仍是两套任务（monitor 管发现与下载、push 管飞牛歌单），但它们共享
          「来源订阅 + 定时增量发现」，差别只在「对新增曲目做什么」—— 所以界面上
          合成一个列表、用两个勾选框区分，而不是两个并列的功能页。
          归并逻辑见 services/subscribe.js 的 buildSubscriptions()。
        -->
        <!--
          使用引导：形态照 fnmusic-flow 的 onboarding —— 一块卡里「标题 + N/3 进度 + 收起」，
          下面一排三张步骤卡，完成打勾、文案换成真实数字、每张带跳转按钮。
          （用户 2026-09-23：「引导还是没看到。我需要的是顶部大卡片式的那种」+「你看他怎么做的」）
          收起**由用户点**（flow 也是如此，不自动消失），点了以后记窗口记忆，横幅上一眼能看到「展开」。
        -->
        <div v-if="!pushGuideCollapsed"
          class="rounded-[var(--ys-radius-block)] border border-[var(--ys-border)] bg-white p-4 sm:p-5 space-y-3">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div class="min-w-0 flex-1">
              <p class="text-[10px] font-bold uppercase tracking-wide text-emerald-600">首次使用</p>
              <h3
                class="mt-1 text-[15px] font-semibold text-gray-800"
                title="一条订阅 = 一个来源，两个开关各勾一个。"
              >
                {{ pushGuideAllDone ? '一切就绪，之后每轮自动追新' : '三步即可开始' }}
              </h3>
            </div>
            <div class="flex shrink-0 items-center gap-2">
              <span class="rounded-full border border-[var(--ys-border)] bg-white px-2.5 py-1 font-mono text-[11px] font-bold text-emerald-600">
                {{ pushGuideDone }} / 3
              </span>
              <button
                class="rounded-lg border border-[var(--ys-border)] px-2.5 py-1 text-[11px] text-gray-500 transition-all hover:bg-[var(--ys-surface-hover)]"
                @click="hidePushGuide"
              >{{ pushGuideAllDone ? '收起' : '暂时隐藏' }}</button>
            </div>
          </div>

          <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
            <!--
              2026-10-18 用户：「订阅更新怎么还是那么多的文字，简化一下。」
              步骤卡原来是「标题 + 一整段 hint + 按钮」三行字，三张卡就是三段说明；
              现在整段 hint 收进卡片的 title（悬停可见），卡片只剩「序号 + 标题 + 动作按钮」。
              首次使用仍然看得懂：标题本身就是动作，按钮就是入口。
            -->
            <div v-for="s in pushGuideSteps" :key="s.id"
              class="flex flex-col rounded-xl border p-3.5"
              :class="s.done ? 'border-emerald-200 bg-emerald-50/40' : 'border-[var(--ys-border)]'"
              :title="s.done ? s.doneHint : s.hint">
              <div class="flex items-center gap-2.5">
                <span :class="[
                  'flex h-[23px] w-[23px] shrink-0 items-center justify-center rounded-full text-[12px] font-extrabold',
                  s.done ? 'bg-emerald-50 text-emerald-600' : 'bg-emerald-50 text-emerald-600',
                ]">
                  <Check v-if="s.done" class="h-3 w-3" />
                  <template v-else>{{ s.no }}</template>
                </span>
                <b class="min-w-0 flex-1 truncate text-[13px]" :class="s.done ? 'text-emerald-600' : 'text-gray-700'">{{ s.title }}</b>
                <Check v-if="s.done" class="h-3.5 w-3.5 shrink-0 text-emerald-600" />
              </div>
              <div class="mt-3 flex flex-wrap gap-1.5">
                <button
                  :class="[
                    'ys-btn ys-btn-sm',
                    s.done ? 'border border-[var(--ys-border)] text-gray-600 hover:bg-[var(--ys-surface-hover)]' : 'ys-btn-primary',
                  ]"
                  @click="runGuideAction(s)"
                >{{ s.action.label }}</button>
              </div>
            </div>
          </div>
        </div>
        <!--
          工具栏（2026-10-30 用户：「引导文字和按钮可以与下面多选全部执行,新建订阅一行」）

          以前：收起态是一条独立的白卡横幅，展开态是一条「首次使用 · N/3」条，
          两种态各占一整行，然后把多选 / 全部执行 / 新建订阅挤在下一行。
          现在合成**一行**：左边是引导的状态与入口（纯文字级，不占版面），
          右边是三个动作。工具栏只留一行，列表就能早一点出现在第一屏。

          全部执行（GitHub issue #6，@jinjinfun：「大佬订阅里建议增加一键下载到本地，
          一键同步到飞牛歌单，一键执行。」）—— 之前只有行内的「立即执行」，
          订阅一多就得一行一行点，批量这件事完全没有入口。

          依次提交，避免同时发起大量请求。run 接口异步执行，等待响应只代表已接受，
          不代表发现、同步或下载完成；实际并发与同曲去重由各服务端任务管理。

          title 挂在 span 上：禁用状态的 button 在多数浏览器里收不到 hover 事件，
          挂在它自己的 title 上等于没写 —— 用户会觉得「灰着但不告诉我为什么」。

          按钮统一用全站 `.ys-btn` 系列（2026-10-30 v2.28 飞牛化后统一 8px 圆角 /
          12px 字 / 32px 高），不再手抄 emerald 实心色 —— 主按钮走 `.ys-btn-primary`
          （钴蓝 `--ys-accent`），与设置页、命名规则面板同一套。
        -->
        <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
          <div class="flex min-w-0 items-center gap-2 text-[11px] text-[var(--ys-text-muted)]">
            <span v-if="pushGuideCollapsed" class="flex items-center gap-1.5">
              <span class="flex h-4 w-4 items-center justify-center rounded-full bg-emerald-50 text-emerald-600">
                <Check class="h-2.5 w-2.5" />
              </span>
              使用引导已收起
            </span>
            <span v-else class="flex items-center gap-1.5">
              <span class="h-1.5 w-1.5 rounded-full" :class="pushGuideAllDone ? 'bg-emerald-600' : 'bg-[var(--ys-accent)]'"></span>
              首次使用 · 已完成
              <b class="tabular-nums text-[var(--ys-text)]">{{ pushGuideDone }}/{{ pushGuideSteps.length }}</b>
            </span>
            <button
              class="shrink-0 text-[11px] font-medium text-[var(--ys-accent)] hover:underline"
              @click="pushGuideCollapsed ? openPushGuide() : hidePushGuide()"
            >{{ pushGuideCollapsed ? '展开看看' : '收起' }}</button>
          </div>

          <div class="flex flex-wrap items-center justify-end gap-1.5">
            <button
              v-if="runAllBusy"
              class="ys-btn ys-btn-sm"
              :disabled="runAllStopRequested"
              title="当前请求返回后停止提交，已开始的后台任务会继续"
              @click="stopRunAll"
            >{{ runAllStopRequested ? '停止中…' : '停止' }}</button>

            <!--
              用户 2026-10-25：「多选后右上角展示删除」—— 删除落在工具栏最右，
              没勾任何订阅时不出现，避免一个点了没用的红按钮常驻。
              进入选择态用「多选」按钮（与飞牛同步历史同一套习惯：勾选框 + 全选 + 批量按钮）。
            -->
            <template v-if="subSelectMode">
              <span class="text-[11px] text-[var(--ys-text-muted)]">
                已选 <b class="tabular-nums text-[var(--ys-text)]">{{ subSelected.size }}</b> / {{ subscriptions.length }}
              </span>
              <button
                class="ys-btn ys-btn-sm ys-btn-ghost"
                :disabled="subDeleting"
                @click="toggleAllSubs"
              >{{ subAllSelected ? '全不选' : '全选' }}</button>
              <button
                class="ys-btn ys-btn-sm ys-btn-ghost"
                :disabled="subDeleting"
                @click="exitSubSelect"
              >取消</button>
              <button
                v-if="subSelected.size"
                class="ys-btn ys-btn-sm ys-btn-danger"
                :disabled="subDeleting"
                title="只删除选中订阅的两侧任务记录；不删除已下载文件或飞牛歌单中的歌曲"
                @click="batchRemoveRows"
              >{{ subDeleting ? '删除中…' : removeArmKey === '__batch__' ? `确认删除 ${subSelected.size} 条？` : `删除（${subSelected.size}）` }}</button>
              <p v-if="removeArmKey === '__batch__'" class="w-full text-[11px] leading-snug text-rose-700" role="status">
                将删除选中 {{ subSelected.size }} 条订阅的两侧任务记录；不会删除已下载文件或飞牛歌单中的歌曲。5 秒内再点一次确认。
              </p>
            </template>
            <button
              v-else
              class="ys-btn ys-btn-sm"
              :disabled="!subscriptions.length"
              title="进入多选：勾选多条订阅后一次删掉"
              @click="enterSubSelect"
            >多选</button>

            <span v-if="!subSelectMode" class="inline-flex" :title="runAllTitle">
              <button
                class="ys-btn ys-btn-sm"
                :disabled="runAllBusy || !runnableRows.length"
                @click="runAll"
              >{{ runAllText }}</button>
            </span>
            <button
              v-if="!subSelectMode"
              class="ys-btn ys-btn-sm ys-btn-primary"
              @click="openCreate"
            >新建订阅</button>
          </div>
        </div>

        <!--
          飞牛没连上不影响「下载」这一位，但「同步飞牛」建不出来 —— 提前说清，
          别等用户勾了才报错（勾选框会置灰并带上原因）。
        -->
        <p
          v-if="!fnosConnected"
          class="rounded-[var(--ys-radius-block)] border border-amber-100 bg-amber-50/70 px-4 py-2.5 text-[11px] text-amber-900/80"
          title="到「账号连接」登录飞牛即可；只勾「下载到本地曲库」不受影响。"
        >
          <b class="text-amber-700">飞牛音乐未连接</b>
          <span class="ml-1">，暂时建不了「同步到飞牛歌单」</span>
        </p>

        <div v-if="!subscriptions.length" class="rounded-[var(--ys-radius-block)] border border-dashed border-[var(--ys-border)] bg-[var(--ys-surface-sunken)] py-12 text-center">
          <p class="text-[12px] text-gray-500">还没有订阅 —— 点右上角「新建订阅」开始</p>
        </div>

          <!--
            卡片网格（2026-10-30 用户：「已订阅的列表,可以用一行两个或者优化为卡片吧。
            替我优化卡片中的多余文字和重复按钮」）

            · 一行两张：`sm:grid-cols-2`，宽屏一屏能看到 4~6 条订阅，不用一路往下滚；
              窄屏自然回落到一列。
            · 卡片瘦身：原来一条订阅里有十来个元素抢视线。现在——
              - 名称 + 来源 + 至多两颗 chip（待下载 / 同步失败），其余零碎状态
                收进一句悬停说明（见 rowNote / rowNoteTitle）。
              - 动作只留「执行」一个按钮（原来「补下载 N 首 / 立即执行 / 设置 /
                删除」四个）：补下载本来就是执行的一部分，设置与删除都收进展开区，
                整张卡片点一下就是展开 / 收起 —— 与「点整行即选中」的多选习惯一致。
              - 灰字信息从四段并成一行：「每 6 小时 · 歌单名 · 10-30 20:11」。
              - 两个能力位从可点药丸改成**只读标签**（开 = 强调色圆点 + 名，
                关 = 灰字划线），开关动作进展开区，卡片只陈述「这条订阅在做什么」。
          -->
          <div v-else class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div
            v-for="row in subscriptions" :key="row.key"
            :id="`subscription-${row.key}`"
            class="flex scroll-mt-4 cursor-pointer flex-col rounded-[var(--ys-radius-block)] border bg-white p-4 transition-colors"
            :class="[
              subSelected.has(row.key) ? 'border-[var(--ys-accent)] bg-[var(--ys-accent-soft)]/40' : 'border-[var(--ys-border)]',
              subSelectMode ? '' : 'hover:border-[var(--ys-line-strong)]',
            ]"
            @click="onSubCardClick(row, $event)"
          >
            <div class="flex items-start justify-between gap-3">
              <input
                v-if="subSelectMode"
                type="checkbox"
                class="mt-1 h-3.5 w-3.5 shrink-0"
                :checked="subSelected.has(row.key)"
                :aria-label="`选择 ${row.name}`"
                @change="toggleSubSelect(row.key)"
              />
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-2">
                  <span class="truncate text-[13px] font-semibold text-[var(--ys-text)]" :title="row.name">{{ row.name }}</span>
                  <span class="shrink-0 rounded bg-[var(--ys-surface-sunken)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--ys-text-aux)]">{{ row.sourceLabel }}</span>
                </div>
                <div class="mt-1.5 flex flex-wrap items-center gap-1.5">
                  <!-- 待办：还没下下来的歌。点它就是把缺的这批补下来（= 原来重复的「补下载」按钮） -->
                  <button
                    v-if="row.pendingCount || row.missingCount"
                    class="rounded border border-amber-200 bg-amber-50 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 transition-colors hover:bg-amber-100 disabled:opacity-50"
                    :disabled="!!busyKey || runAllBusy"
                    :title="fillHint(row)"
                    @click.stop="fillRow(row)"
                  >{{ fillingKey === row.key && fillProgress ? `入队中 ${fillProgress}` : `待下载 ${row.pendingCount + row.missingCount} 首` }}</button>
                  <span v-if="row.lastError" class="max-w-[130px] truncate rounded border border-rose-200 bg-[#fff1f0] px-1.5 py-0.5 text-[10px] text-[var(--ys-danger)]" :title="row.lastError">同步失败</span>
                  <span v-if="rowNote(row)" class="rounded bg-[var(--ys-surface-sunken)] px-1.5 py-0.5 text-[10px] text-[var(--ys-text-aux)]" :title="rowNoteTitle(row)">{{ rowNote(row) }}</span>
                  <span v-if="rowBusy(row)" class="animate-pulse rounded bg-blue-50 px-1.5 py-0.5 text-[10px] text-blue-600">处理中</span>
                </div>
              </div>
              <div class="flex shrink-0 flex-col items-end gap-1">
                <button
                  class="ys-btn ys-btn-sm shrink-0"
                  :disabled="!!busyKey || runAllBusy || (!row.download && !row.fnos)"
                  :title="row.download
                    ? '立刻检查一遍有没有新歌，并把缺的直接下到本地曲库'
                    : '立刻检查一遍有没有新歌（没勾「下载到本地曲库」，只登记不下载）'"
                  @click.stop="runRow(row)"
                >
                  {{ rowBusy(row) ? '执行中…' : (row.download ? '执行并下载' : '立即执行') }}
                </button>
                <!-- 只停这一轮：不关订阅，下一轮照常。跑完/队列空了就自动消失 -->
                <button
                  v-if="isRoundActive(row)"
                  class="text-[10px] leading-none text-[var(--ys-text-aux)] underline decoration-dotted underline-offset-2 transition-colors hover:text-[var(--ys-danger)] disabled:opacity-50"
                  :disabled="stoppingRoundKey === row.key"
                  :title="'只停这一轮：不再补下新的歌，订阅本身保持开启（下一轮照常）。已交给下载队列的任务可能还会收尾'"
                  @click.stop="stopRowRun(row)"
                >{{ stoppingRoundKey === row.key ? '正在停止…' : '停止本轮' }}</button>
              </div>
            </div>

            <!-- 一行灰字：间隔 · 歌单 · 上次发现（异常时补原因） -->
            <p class="mt-2 truncate text-[11px] text-[var(--ys-text-aux)]" :title="rowSummary(row)">{{ rowSummary(row, false) }}</p>

            <!--
              能力位是可点的开关。强调色圆点表示开启，灰色圆点表示关闭。
              现在点一下就切这个能力位（关着 → 开启；开着 → 停止），
              与新建订阅时那两颗药丸同一个语义：「停止」两侧一起停，见 subscribe.js setCapability。
              `hasDownload` / `hasFnos` 为 false 表示这条订阅压根没有那一侧的任务（勾着也没用），
              保持只读并说明原因。
            -->
            <div class="mt-2.5 flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                class="ys-press inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10.5px] transition-colors disabled:cursor-not-allowed disabled:opacity-50"
                :class="row.download
                  ? 'bg-[var(--ys-accent-soft)] text-[var(--ys-accent)] hover:brightness-95'
                  : 'bg-[var(--ys-surface-sunken)] text-[var(--ys-text-muted)] hover:text-[var(--ys-text)]'"
                :disabled="!!busyKey || runAllBusy || (!row.hasDownload && !canCreateFromRow(row))"
                :title="capToggleTitle(row, 'download')"
                :aria-pressed="!!row.download"
                @click.stop="toggleCapability(row, 'download')"
              >
                <span class="h-1.5 w-1.5 rounded-full" :class="row.download ? 'bg-[var(--ys-accent)]' : 'bg-[var(--ys-line-strong)]'"></span>
                下载到本地曲库
              </button>
              <button
                type="button"
                class="ys-press inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10.5px] transition-colors disabled:cursor-not-allowed disabled:opacity-50"
                :class="row.fnos
                  ? 'bg-emerald-50 text-emerald-600 hover:brightness-95'
                  : 'bg-[var(--ys-surface-sunken)] text-[var(--ys-text-muted)] hover:text-[var(--ys-text)]'"
                :disabled="!!busyKey || runAllBusy || (!row.hasFnos && !canCreateFromRow(row))"
                :title="capToggleTitle(row, 'fnos')"
                :aria-pressed="!!row.fnos"
                @click.stop="toggleCapability(row, 'fnos')"
              >
                <span class="h-1.5 w-1.5 rounded-full" :class="row.fnos ? 'bg-emerald-600' : 'bg-[var(--ys-line-strong)]'"></span>
                同步到飞牛歌单
              </button>
              <div class="ml-auto flex flex-wrap items-center justify-end gap-2">
                <button
                  v-if="row.fnos"
                  class="text-[10.5px] text-[var(--ys-text-aux)] transition-colors hover:text-[var(--ys-text)] disabled:opacity-50"
                  :disabled="!!busyKey || runAllBusy"
                  title="只停「同步到飞牛歌单」，本地下载继续跑。要恢复就在设置里再打开"
                  @click.stop="stopPushOnly(row)"
                >仅停推送</button>
                <button
                  v-if="expandedKey !== row.key"
                  class="text-[10.5px] text-[var(--ys-text-aux)] transition-colors hover:text-[var(--ys-text)]"
                  @click.stop="toggleExpand(row)"
                >设置</button>
                <button
                  class="text-[10.5px] text-[var(--ys-danger)] transition-colors hover:underline disabled:opacity-40"
                  :disabled="runAllBusy || subDeleting"
                  title="删除这条订阅：只删两侧任务记录；已下载的文件和飞牛歌单里的歌都不受影响"
                  @click.stop="requestRemoveRow(row)"
                >{{ removeArmKey === row.key ? '确认删除？' : '删除' }}</button>
                <p v-if="removeArmKey === row.key" class="w-full text-[10px] leading-snug text-rose-700" role="status">
                  将删除「{{ row.name }}」两侧任务记录；不会删除已下载文件或飞牛歌单中的歌曲。5 秒内再点一次确认。
                </p>
              </div>
            </div>

            <!--
              ══ 版本存疑：让用户自己拿主意 ══
              用户 2026-10-23：「如果歌曲版本不同，则在任务状态里显示让用户抉择本地歌曲
              还是重新下载其他版本。」

              为什么必须问：推送匹配里命中了本地文件，但**时长差得多**（现场版 / 翻唱 /
              另一个 remix）。这时若擅自用本地那版，用户会在飞牛歌单里看到一首「名字对、
              内容不对」的歌，而且很久都发现不了；若擅自重下一版，又可能把用户精心收的
              那个版本挤掉。所以只陈述事实 + 给两个按钮，不预设默认值。

              没有冲突的行这里整块不渲染（不占高度、不打扰）。
            -->
            <div
              v-if="row.localConflicts && row.localConflicts.length"
              class="mt-3 rounded-lg border border-amber-200 bg-amber-50/70 p-3"
              @click.stop
            >
              <p class="text-[12px] font-bold text-amber-800">
                有 {{ row.localConflicts.length }} 首本地已有、但版本对不上
              </p>
              <p class="mt-1 text-[11px] leading-relaxed text-amber-700">
                名字对得上，时长差得多（多半是现场版 / 翻唱 / 另一个 remix）。用本地这版可能不是你想要的；重下会另存一份，不会删掉本地文件。
              </p>
              <div class="mt-2 space-y-2">
                <div
                  v-for="c in row.localConflicts"
                  :key="c.key"
                  class="rounded-lg border border-amber-200/70 bg-white/80 px-2.5 py-2"
                >
                  <p class="truncate text-[12px] font-medium text-gray-800" :title="c.name">
                    {{ c.name }}<span v-if="c.artist" class="text-gray-500"> · {{ c.artist }}</span>
                  </p>
                  <p class="mt-0.5 text-[10.5px] text-amber-700">{{ c.reason }}</p>
                  <div class="mt-1.5 flex flex-wrap gap-1.5">
                    <button
                      type="button"
                      class="ys-press rounded-lg border border-emerald-200 bg-emerald-50 px-2.5 py-1 text-[11px] font-medium text-emerald-600 transition-colors hover:border-emerald-200 hover:bg-emerald-50"
                      title="就用盘上这一版：不再下载，歌单里挂本地文件"
                      @click="resolveLocalConflict(row, c, 'local')"
                    >用本地这一版</button>
                    <button
                      type="button"
                      class="ys-press rounded-lg border border-[var(--ys-border)] bg-white px-2.5 py-1 text-[11px] font-medium text-gray-600 transition-colors hover:border-emerald-200 hover:text-emerald-600"
                      title="按订阅设置的目标音质重新下一版（不改动本地已有文件）"
                      @click="resolveLocalConflict(row, c, 'download')"
                    >重新下载其他版本</button>
                  </div>
                </div>
              </div>
            </div>

            <!-- 设置：只展开当前行（订阅多起来时整页会被撑得很长） -->
            <div v-if="expandedKey === row.key" class="mt-3 space-y-3 rounded-lg border border-[var(--ys-border)] bg-[var(--ys-surface-sunken)] p-3" @click.stop>
              <!--
                两个能力位**并排成卡片**（用户 2026-10-07：「可以用一行多个，每个按照
                卡片形式展示按钮和文字标题，简介就可以」）。一屏内同时看到「下载」与「同步」。
                单选控件（音质 / 保留期 / 间隔）沿用全站设置页口径：
                13px 字、8px 圆角、`--ys-line-control` 描边；焦点样式交给 @layer base 的统一规则。
              -->
              <!--
                2026-11-01：展开区以前只按 `hasDownload` / `hasFnos` 显示字段 ——
                某一侧压根没建过任务时，这里连开关都不画，用户只能「删除 + 重建」。
                现在这两颗是可点开关：关着点一下就保存并启用，开着点一下就停。
              -->
              <div class="flex flex-wrap items-center gap-1.5">
                <!-- 2026-11-01（用户：绿框里那行字可以去掉）：两个开关本身已经写明
                     「下载到本地」「同步」，再加一句「这个订阅要做什么」是多余的说明。 -->
                <button
                  type="button"
                  class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-medium transition-all disabled:opacity-50"
                  :class="editForm.wantDownload
                    ? 'bg-emerald-600 text-white'
                    : 'bg-[var(--ys-surface-control)] text-gray-600 hover:bg-[var(--ys-surface-hover)]'"
                  :disabled="!row.hasDownload && !canCreateFromRow(row)"
                  :title="!row.hasDownload && !canCreateFromRow(row)
                    ? row.blockReason || '这个来源缺少歌单链接或 ID，暂时建不了下载任务'
                    : '勾上并保存：每轮发现的新歌自动下到本地曲库'"
                  @click="editForm.wantDownload = !editForm.wantDownload"
                >
                  <Check v-if="editForm.wantDownload" class="h-3 w-3" />
                  下载到本地曲库
                </button>
                <button
                  type="button"
                  class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-medium transition-all disabled:opacity-50"
                  :class="editForm.wantFnos
                    ? 'bg-emerald-600 text-white'
                    : 'bg-[var(--ys-surface-control)] text-gray-600 hover:bg-[var(--ys-surface-hover)]'"
                  :disabled="(!row.hasFnos && !canCreateFromRow(row)) || !fnosConnected"
                  :title="!fnosConnected
                    ? '飞牛音乐未连接，先到「账号连接」登录'
                    : (!row.hasFnos && !canCreateFromRow(row)
                      ? row.blockReason || '这个来源缺少歌单链接或 ID，暂时建不了推送任务'
                      : '勾上并保存：已有歌曲引用曲库文件，其他可播歌曲写入在线条目')"
                  @click="editForm.wantFnos = !editForm.wantFnos"
                >
                  <Check v-if="editForm.wantFnos" class="h-3 w-3" />
                  同步到飞牛歌单
                </button>
              </div>

              <div class="grid grid-cols-1 gap-3 lg:grid-cols-2">
                <div v-if="row.hasDownload || editForm.wantDownload" class="space-y-2.5 rounded-lg border border-[var(--ys-border)] bg-white p-3">
                  <p class="text-[12px] font-semibold text-[var(--ys-text)]">下载到本地曲库</p>
                  <label class="block">
                    <span class="mb-1 block text-[11px] text-[var(--ys-text-muted)]">目标音质</span>
                    <select v-model="editForm.quality" class="w-full rounded-[var(--ys-radius-control)] border border-[var(--ys-line-control)] bg-white px-2.5 py-1.5 text-[12px]">
                      <option value="lossless">无损 (FLAC)</option>
                      <option value="hires">Hi-Res</option>
                      <option value="high">较高 (≈320k)</option>
                      <option value="standard">标准 (≈128k)</option>
                    </select>
                  </label>
                  <!--
                    用户 2026-09-22：「手动选择，或者手动输入」——
                    既有预设药丸（常用值一键选），也能直接填任意数（上限 300，后端 MaxDownloadsPerRun）。
                  -->
                  <div>
                    <span class="mb-1 block text-[11px] text-[var(--ys-text-muted)]">每次下载数量</span>
                    <div class="flex flex-wrap items-center gap-1">
                      <button
                        v-for="opt in batchOptions" :key="opt"
                        class="rounded-lg border px-2 py-1 text-[11px] font-medium tabular-nums transition-colors"
                        :class="editForm.max_downloads === opt
                          ? 'border-transparent bg-[var(--ys-accent-soft)] text-[var(--ys-accent)]'
                          : 'border-[var(--ys-line-control)] bg-white text-[var(--ys-text-muted)] hover:bg-[var(--ys-surface-hover)]'"
                        @click="editForm.max_downloads = opt"
                      >{{ opt }}</button>
                      <input
                        v-model.number="editForm.max_downloads"
                        type="number" min="1" max="300"
                        class="w-16 rounded-lg border border-[var(--ys-line-control)] px-2 py-1 text-[11px] tabular-nums"
                        title="也可以直接填一个数（1~300）"
                      />
                    </div>
                  </div>
                  <label class="block">
                    <span class="mb-1 block text-[11px] text-[var(--ys-text-muted)]">排除关键词</span>
                    <input v-model="editForm.exclude_kw" class="w-full rounded-[var(--ys-radius-control)] border border-[var(--ys-line-control)] px-2.5 py-1.5 text-[12px]" placeholder="伴奏,Live" />
                  </label>
                </div>

                <div v-if="row.hasFnos || editForm.wantFnos" class="space-y-2.5 rounded-lg border border-[var(--ys-border)] bg-white p-3">
                  <p class="text-[12px] font-semibold text-[var(--ys-text)]">同步到飞牛歌单</p>
                  <label class="block">
                    <span class="mb-1 block text-[11px] text-[var(--ys-text-muted)]">目标歌单名</span>
                    <input v-model="editForm.target_title" class="w-full rounded-[var(--ys-radius-control)] border border-[var(--ys-line-control)] px-2.5 py-1.5 text-[12px]" placeholder="留空用订阅名" />
                  </label>
                  <div class="grid grid-cols-2 gap-2">
                    <label class="block">
                      <span class="mb-1 block text-[11px] text-[var(--ys-text-muted)]">保留期</span>
                      <select v-model="editForm.retention_mode" class="w-full rounded-[var(--ys-radius-control)] border border-[var(--ys-line-control)] bg-white px-2.5 py-1.5 text-[12px]">
                        <option value="keep">永久保留</option>
                        <option value="days">按天移除</option>
                      </select>
                    </label>
                    <label v-if="editForm.retention_mode === 'days'" class="block">
                      <span class="mb-1 block text-[11px] text-[var(--ys-text-muted)]">保留天数</span>
                      <input v-model.number="editForm.retention_days" type="number" min="1" class="w-full rounded-[var(--ys-radius-control)] border border-[var(--ys-line-control)] px-2.5 py-1.5 text-[12px] tabular-nums" />
                    </label>
                  </div>
                  <p class="text-[11px] leading-relaxed text-[var(--ys-text-aux)]">
                    只清理本任务推送过的曲目。
                  </p>
                </div>
              </div>

              <div class="flex flex-wrap items-center gap-1.5 border-t border-[var(--ys-border)] pt-3">
                <span class="text-[11px] text-[var(--ys-text-muted)]">检查间隔</span>
                <button
                  v-for="opt in intervalOptions" :key="opt.value"
                  class="rounded-lg border px-2.5 py-1 text-[11px] font-medium transition-colors"
                  :class="editForm.interval_minutes === opt.value
                    ? 'border-transparent bg-[var(--ys-accent-soft)] text-[var(--ys-accent)]'
                    : 'border-[var(--ys-line-control)] bg-white text-[var(--ys-text-muted)] hover:bg-[var(--ys-surface-hover)]'"
                  @click="editForm.interval_minutes = opt.value"
                >{{ opt.label }}</button>
                <button
                  class="ys-btn ys-btn-sm ys-btn-primary ml-auto"
                  :disabled="!!busyKey || runAllBusy"
                  @click="onSaveSettings(row)"
                >保存设置</button>
              </div>
            </div>
          </div>
        </div>

        <section id="push-run-history" class="scroll-mt-4 overflow-hidden rounded-xl border border-[var(--ys-border)] bg-white" aria-labelledby="push-history-title">
          <div class="border-b border-[var(--ys-border)] px-4 py-2 sm:px-5">
            <div class="flex flex-wrap items-center justify-between gap-x-3 gap-y-0.5">
              <div class="flex min-w-0 flex-wrap items-baseline gap-x-2">
                <h3 id="push-history-title" class="text-sm font-semibold text-[var(--ys-text)]">飞牛同步历史</h3>
                <span v-if="pushRuns.length" class="text-xs text-[var(--ys-text-muted)]">最近 {{ pushRuns.length }} 次<template v-if="pushRunCollapsed.length < visiblePushRuns.length"> · 合并为 {{ pushRunCollapsed.length }} 条</template></span>
              </div>
              <div v-if="pushRuns.length" class="flex flex-wrap items-center gap-1">
                <button
                  v-if="pushRunAttentionRows || pushRunOnlyAttention"
                  class="min-h-10 rounded-lg px-2.5 text-xs font-medium"
                  :class="pushRunOnlyAttention ? 'bg-amber-100 text-amber-900' : 'text-amber-800 hover:bg-amber-50'"
                  :aria-pressed="pushRunOnlyAttention"
                  @click="setPushRunFilter(!pushRunOnlyAttention)"
                >仅看需关注（{{ pushRunAttentionRows }}）</button>
                <button
                  class="min-h-10 rounded-lg px-2.5 text-xs text-[var(--ys-text-muted)] hover:bg-[var(--ys-surface-hover)] disabled:opacity-50"
                  :disabled="clearingRuns"
                  :aria-expanded="pushRunManage"
                  @click="togglePushRunManage"
                >{{ pushRunManage ? '完成管理' : '管理记录' }}</button>
              </div>
            </div>
            <div v-if="pushRunManage" class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-[var(--ys-border)] pt-1 text-xs text-[var(--ys-text-muted)]">
              <label class="flex min-h-10 cursor-pointer items-center gap-2">
                <input type="checkbox" class="h-4 w-4" :checked="allPushRunsSelected" :indeterminate="pushRunSelected.size > 0 && !allPushRunsSelected" :disabled="clearingRuns || !visiblePushRuns.length" @change="toggleAllPushRuns" />
                全选当前列表
              </label>
              <span v-if="pushRunSelected.size">已选 {{ pushRunSelected.size }} 条</span>
              <div class="flex flex-wrap items-center gap-1 sm:ml-auto">
                <button
                  v-if="pushRunSelected.size"
                  :disabled="clearingRuns"
                  class="min-h-10 rounded-lg px-2.5 font-medium disabled:opacity-50"
                  :class="clearArm === 'sel' ? 'bg-rose-600 text-white' : 'text-rose-700 hover:bg-rose-50'"
                  @click="clearArm === 'sel' ? clearPushRuns(Array.from(pushRunSelected)) : armClear('sel')"
                >{{ clearArm === 'sel' ? `确认清除 ${pushRunSelected.size} 条？` : `清除选中（${pushRunSelected.size}）` }}</button>
                <button
                  :disabled="clearingRuns"
                  class="min-h-10 rounded-lg px-2.5 font-medium disabled:opacity-50"
                  :class="clearArm === 'all' ? 'bg-rose-600 text-white' : 'text-rose-700 hover:bg-rose-50'"
                  @click="clearArm === 'all' ? clearPushRuns([]) : armClear('all')"
                >{{ clearingRuns ? '清除中…' : clearArm === 'all' ? '确认清除全部历史？' : '清除全部' }}</button>
              </div>
              <p v-if="clearArm === 'all'" class="w-full pb-1 text-rose-700">将清除所有同步记录，含当前列表未显示的记录。</p>
            </div>
          </div>
          <p v-if="!pushRuns.length" class="px-5 py-6 text-center text-xs text-[var(--ys-text-muted)]">执行「同步到飞牛歌单」后，这里会显示时间和结果。</p>
          <p v-else-if="!visiblePushRuns.length" class="px-5 py-6 text-center text-xs text-[var(--ys-text-muted)]">最近 {{ pushRuns.length }} 次没有需要关注的记录。</p>
          <div v-else class="max-h-[min(260px,45dvh)] divide-y divide-[var(--ys-border)] overflow-y-auto" data-hl-group="push">
            <article
              v-for="r in pushRunCollapsed" :key="r.id"
              :data-hl="hlAttr('push', r.id)"
              class="flex items-start gap-2.5 px-4 py-3 sm:px-5"
              :class="pushRunManage && (pushRunSelected.has(r.id) ? 'cursor-pointer bg-[var(--ys-accent-soft)]' : 'cursor-pointer hover:bg-[var(--ys-surface-hover)]')"
              @click="onPushRunClick(r, $event)"
            >
              <input
                v-if="pushRunManage" type="checkbox" class="mt-0.5 h-4 w-4 shrink-0"
                :checked="pushRunSelected.has(r.id)" :disabled="clearingRuns" :aria-label="`选择 ${r.name} ${r.time.text} 的记录`"
                @click.stop @change="togglePushRunSelect(r.id)"
              />
              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-center gap-x-2 gap-y-1.5">
                  <h4 class="min-w-0 text-[13px] font-semibold text-[var(--ys-text)] [overflow-wrap:anywhere]">{{ r.name }}</h4>
                  <span class="shrink-0 rounded-full px-2 py-0.5 text-[11px] font-medium" :class="pushRunToneClass(r.tone)">{{ r.status }}</span>
                  <span v-if="r.repeat > 1" class="shrink-0 rounded-full bg-[var(--ys-surface-sunken)] px-2 py-0.5 text-[11px] text-[var(--ys-text-muted)]" :title="`这 ${r.repeat} 次结果相同，最早一次 ${r.since}`">连续 {{ r.repeat }} 次</span>
                  <div class="flex w-full flex-wrap items-center gap-x-2 text-xs text-[var(--ys-text-muted)] sm:ml-auto sm:w-auto">
                    <time v-if="r.time.datetime" class="tabular-nums" :datetime="r.time.datetime" :title="r.time.exact">{{ r.time.text }}</time>
                    <span v-else>时间未知</span>
                    <span v-if="r.trigger">· {{ r.trigger }}</span>
                  </div>
                </div>
                <p class="mt-1.5 text-[13px] leading-relaxed [overflow-wrap:anywhere]" :class="r.tone === 'failed' ? 'text-rose-700' : 'text-[var(--ys-text-secondary)]'">{{ r.summary }}</p>
                <div v-if="r.action || r.attention && subscriptionForRun(r) || r.hasDetails" class="mt-0.5 flex flex-wrap items-center gap-x-4">
                  <button
                    v-if="r.action"
                    class="min-h-9 text-xs font-medium text-[var(--ys-accent-strong)] hover:underline"
                    @click.stop="navigateTo(r.action.view, r.action.segment)"
                  >{{ r.action.label }}</button>
                  <button
                    v-else-if="r.attention && subscriptionForRun(r)"
                    class="min-h-9 text-xs font-medium text-[var(--ys-accent-strong)] hover:underline"
                    @click.stop="openRunSubscription(r)"
                  >查看订阅</button>
                  <button
                    v-if="r.hasDetails"
                    class="min-h-9 text-xs text-[var(--ys-text-muted)] hover:underline"
                    :aria-expanded="expandedRunId === r.id"
                    @click.stop="expandedRunId = expandedRunId === r.id ? '' : r.id"
                  >{{ expandedRunId === r.id ? '收起详情' : '查看详情' }}</button>
                </div>
                <div v-if="expandedRunId === r.id" class="mt-1 space-y-2 rounded-lg bg-[var(--ys-surface-sunken)] px-3 py-2.5 text-xs leading-relaxed [overflow-wrap:anywhere]" @click.stop>
                  <!--
                    详情按「实际改动 / 需要留意 / 手动调整 / 无效果 / 重复已存在 / 本次统计」分组，
                    免得「改了歌单的」「只是重复的」「压根没生效的」混在一行灰字里看不清。
                  -->
                  <div v-for="group in r.groups" :key="group.key" class="space-y-1">
                    <p v-if="group.title" class="text-[11px] font-semibold" :class="runGroupTitleClass(group.tone)">{{ group.title }}</p>
                    <ul v-if="group.lines.length" class="space-y-0.5">
                      <li v-for="(line, li) in group.lines" :key="`${group.key}-line-${li}`" class="flex gap-1.5" :class="runGroupLineClass(group.tone)">
                        <span aria-hidden="true" class="mt-[6px] h-1 w-1 shrink-0 rounded-full" :class="runGroupDotClass(group.tone)"></span>
                        <span>{{ line }}</span>
                      </li>
                    </ul>
                    <ul v-if="group.entries.length" class="list-disc space-y-1 pl-4 text-[var(--ys-text-secondary)]">
                      <li v-for="(entry, ei) in group.entries" :key="`${group.key}-entry-${ei}`">
                        {{ entry.title }}<span v-if="entry.detail" class="text-[var(--ys-text-muted)]"> · {{ entry.detail }}</span>
                      </li>
                      <li v-if="group.more" class="text-[var(--ys-text-muted)]">{{ group.more }}</li>
                    </ul>
                  </div>
                </div>
              </div>
            </article>
          </div>
        </section>

    <Teleport to="body">
      <div v-if="showCreate" class="fixed inset-0 z-50 flex items-center justify-center bg-black/45 p-4" @click.self="showCreate = false">
        <div class="max-h-[85vh] w-full max-w-[520px] overflow-y-auto rounded-2xl bg-white shadow-2xl">
          <div class="flex items-center justify-between border-b border-[var(--ys-border)] px-5 py-3.5">
            <h3 class="text-sm font-semibold text-gray-800">新建订阅</h3>
            <button class="text-gray-500 hover:text-gray-600" @click="showCreate = false">✕</button>
          </div>

          <div class="max-h-[70vh] space-y-4 overflow-y-auto px-5 py-4">
            <!-- 名称 -->
            <label class="block">
              <span class="mb-1.5 block text-[12px] font-medium text-gray-600">订阅名称</span>
              <input v-model="form.name" class="w-full rounded-lg border border-[var(--ys-line-control)] px-3 py-2 text-[13px] outline-none" placeholder="例如：每周新歌" />
            </label>

            <!--
              来源两种：粘贴公开歌单链接（可订阅可下载）/ 已登录账号里的歌单与每日推荐。
              账号来源没有可粘贴的链接，「每日推荐」监控侧也不支持 → 只能同步飞牛。
            -->
            <div>
              <span class="mb-1.5 block text-[12px] font-medium text-gray-600">订阅来源</span>
              <div class="mb-2 flex gap-2">
                <button
                  class="rounded-lg px-3 py-1.5 text-[12px] font-medium transition-all"
                  :class="form.sourceMode === 'link' ? 'bg-emerald-600 text-white' : 'bg-[var(--ys-surface-control)] text-gray-600 hover:bg-[var(--ys-surface-hover)]'"
                  @click="setSourceMode('link')"
                >粘贴歌单链接</button>
                <button
                  class="rounded-lg px-3 py-1.5 text-[12px] font-medium transition-all"
                  :class="form.sourceMode === 'account' ? 'bg-emerald-600 text-white' : 'bg-[var(--ys-surface-control)] text-gray-600 hover:bg-[var(--ys-surface-hover)]'"
                  @click="setSourceMode('account')"
                >从账号选</button>
              </div>

              <template v-if="form.sourceMode === 'link'">
                <textarea v-model="form.links" rows="3"
                          class="w-full rounded-lg border border-[var(--ys-line-control)] px-3 py-2 text-[12px] font-mono outline-none"
                          placeholder="https://music.163.com/playlist?id=123&#10;https://y.qq.com/n/ryqq/playlist/456"></textarea>
                <span class="mt-1 block text-[11px] leading-relaxed text-gray-500">
                  网易云 / QQ 公开歌单，分享短链也行。每行一个。
                </span>
              </template>

              <template v-else>
                <div class="mb-2 flex gap-2">
                  <button
                    v-for="p in [{ id: 'netease', name: '网易云' }, { id: 'qq', name: 'QQ 音乐' }]" :key="p.id"
                    class="rounded-lg px-3 py-1 text-[12px] font-medium transition-all"
                    :class="form.provider === p.id ? 'bg-emerald-600 text-white' : 'bg-[var(--ys-surface-control)] text-gray-600 hover:bg-[var(--ys-surface-hover)]'"
                    @click="changeProvider(p.id)"
                  >{{ p.name }}</button>
                </div>
                <div v-if="sourcesLoading" class="py-1.5 text-[12px] text-gray-500">正在读取账号歌单…</div>
                <InlineNotice v-else-if="sourcesError" :text="sourcesError" />
                <select
                  v-else
                  v-model="form.sourceValue"
                  class="w-full rounded-lg border border-[var(--ys-line-control)] px-3 py-2 text-[13px] outline-none"
                >
                  <option v-for="s in accountSources" :key="s.kind + ':' + s.id" :value="s.kind + ':' + s.id">
                    {{ s.name }}{{ s.count ? `（${s.count} 首）` : '' }}
                  </option>
                </select>
                <span class="mt-1 block text-[11px] leading-relaxed text-gray-500">
                  需先在「账号连接」登录；只能同步飞牛，不能自动下载。
                </span>
              </template>
            </div>

            <!--
              两个能力位：勾什么就建什么（沿用项目里的药丸选中样式）。
              以前一律两条都建，用户会莫名其妙多出一条用不到的推送任务，还得单独去关。
            -->
            <div class="rounded-lg border border-[var(--ys-border)] px-3.5 py-3">
              <div class="space-y-2.5">
                <div class="flex items-start gap-2.5">
                  <button
                    class="flex shrink-0 items-center gap-1.5 rounded-lg px-3 py-1.5 text-[12px] font-medium transition-all disabled:opacity-40"
                    :class="form.wantDownload ? 'bg-emerald-600 text-white' : 'bg-[var(--ys-surface-control)] text-gray-600 hover:bg-[var(--ys-surface-hover)]'"
                    :disabled="form.sourceMode === 'account'"
                    @click="form.wantDownload = !form.wantDownload"
                  >
                    <Check v-if="form.wantDownload" class="h-3.5 w-3.5" />
                    下载到本地曲库
                  </button>
                  <span class="pt-1.5 text-[11px] leading-relaxed text-gray-500">
                    {{ form.sourceMode === 'account'
                      ? '账号来源不能自动下载'
                      : '每轮新歌自动下到本地（音质与上限在设置里改）' }}
                  </span>
                </div>
                <div class="flex items-start gap-2.5">
                  <button
                    class="flex shrink-0 items-center gap-1.5 rounded-lg px-3 py-1.5 text-[12px] font-medium transition-all disabled:opacity-50"
                    :class="form.wantFnos ? 'bg-emerald-600 text-white' : 'bg-[var(--ys-surface-control)] text-gray-600 hover:bg-[var(--ys-surface-hover)]'"
                    :disabled="!fnosConnected"
                    @click="form.wantFnos = !form.wantFnos"
                  >
                    <Check v-if="form.wantFnos" class="h-3.5 w-3.5" />
                    同步到飞牛歌单
                  </button>
                  <span class="pt-1.5 text-[11px] leading-relaxed text-gray-500">
                    {{ fnosConnected ? '已有歌曲引用曲库文件，其他可播歌曲写入在线条目。自动下载由「下载到本地曲库」控制。' : '飞牛音乐未连接，先到「账号连接」登录' }}
                  </span>
                </div>
              </div>
            </div>

            <label class="block">
              <span class="mb-1.5 block text-[12px] font-medium text-gray-600">检查间隔（分钟）</span>
              <input v-model.number="form.interval" type="number" class="w-full rounded-lg border border-[var(--ys-line-control)] px-3 py-2 text-[13px] outline-none" />
            </label>

            <InlineNotice :text="createError" />
          </div>

          <div class="flex justify-end gap-2 border-t border-[var(--ys-border)] px-5 py-3.5">
            <button class="ys-btn" @click="showCreate = false">取消</button>
            <button class="ys-btn ys-btn-primary"
                    :disabled="creating || !canCreateSubscription" @click="createSubscription">
              {{ creating ? '创建中…' : '创建订阅' }}
            </button>
          </div>
        </div>
      </div>
    </Teleport>
  </PageShell>
</template>

<script setup>
/**
 * 订阅更新（PushManager）—— 新框架 v2.4.x 从「曲库管家」拆出来的独立视图。
 *
 * 数据与动作全部来自 services/pushEngine.js（全局单例，App.vue 启动时常驻轮询），
 * 本组件只持有**纯 UI 状态**：引导卡折叠、行内设置表单、新建弹窗、同步历史多选。
 * 拆分的动机：补下载/自动同步以前绑在 LibraryManager 的组件生命周期上，
 * 页面一关引擎就停 —— 现在引擎独立，这个页面开不开都在追新。
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Check, Download, Send, Trash2 } from 'lucide-vue-next'
import { summarizePushRun } from '../services/pushRunSummary'
import PageShell from './PageShell.vue'
import InlineNotice from './InlineNotice.vue'
import { PushAPI, MonitorAPI } from '../api/client'
import { fail, describeError } from '../services/userMsg'
import { ok as flashOk, warn as flashWarn, fail as flashFail } from '../services/feedback'
import { fail as flashErrorText } from '../services/userMsg'
import { navigateTo } from '../services/navBus'
import { hlAttr } from '../services/rowHighlight.js'
import { loadBool, savePref } from '../services/prefs'
import {
  SUBSCRIBE_INTERVAL_MINUTES,
  pushGuideSteps as pushGuideStepsOf,
  pushGuideDoneCount,
  setCapability,
  subscribePlaylist,
} from '../services/subscribe'
import { pushEngine } from '../services/pushEngine'
import { downloadManager } from '../services/downloadManager'
import { submitSubscriptionBatch } from '../services/subscriptionBatch'

const {
  subscriptions, fnosConnected, apiSourceCount, pushRuns,
  fillingKey, fillProgress, busyKey, stoppingRoundKey,
  fillRow, fillHint,
  stopPushOnly, stopRowRun, isRoundActive, runRow, removeRow, saveRowSettings,
  createLinkSubscriptions, createAccountTask,
  reloadAll, loadPushRuns, loadFnosStatus, loadApiSourceCount,
} = pushEngine

// ── 版本存疑：用户拿主意 ──
//
// 两种选择，做的事完全不同：
//   local    —— 不再下载，把这条当作「已经有了」。
//               实现上就是把它从这次推送的「缺」里摘掉：下轮推送会重新匹配，
//               而本地文件还在，因此仍然会以 local_version_diff 出现。
//               所以这里不是「改后端数据」，而是**记下用户的决定**，给下轮推送用。
//   download —— 按订阅设置的目标音质重下一版。走的是与「补下载」同一条入队路径，
//               只是限定了这一首，所以音源/回退/打标全都复用，不另写一套。
const resolvedLocal = ref(new Set())

/** 用户点完按钮后这条冲突的密钥（决定不再重复提示） */
function conflictKeyOf(row, c) {
  return `${row.key}\u0000${c.key}`
}

async function resolveLocalConflict(row, c, choice) {
  if (!row || !c) return
  const key = conflictKeyOf(row, c)
  if (resolvedLocal.has(key)) return
  resolvedLocal.add(key)
  // 立刻从这一行的冲突列表里消失（不等下一轮推送），否则用户会以为没点上
  row.localConflicts = (row.localConflicts || []).filter((x) => x.key !== c.key)

  if (choice === 'local') {
    // 只是「接受现状」：本地文件就是它了，不需要任何写入。
    flashOk(`「${c.name}」按本地这一版处理`)
    return
  }

  try {
    const task = downloadManager.addSong(
      { song_name: c.name, singer: c.artist, source: c.provider === 'qq' ? 'tx' : 'wy' },
      row.source === 'tx' ? 'tx' : 'wy',
      false,
    )
    if (task) {
      task.autoRowKey = row.key
      flashOk(`「${c.name}」已加入下载队列，下完会重新同步`)
    } else {
      flashOk(`「${c.name}」已在下载队列里`)
    }
  } catch (e) {
    resolvedLocal.delete(key)
    row.localConflicts.push(c)
    // userMsg.fail() 只**生成**一句人话（并把原始报错写进日志），不会弹提示；
    // 弹出要交给 feedback.fail()。两件事分开，是为了让同一句文案能复用到行内提示。
    flashFail(flashErrorText('重新下载', e))
  }
}

// ── 刷新 ──
const reloading = ref(false)
async function onRefresh() {
  reloading.value = true
  try {
    await Promise.all([reloadAll(), loadPushRuns(), loadFnosStatus(), loadApiSourceCount()])
  } finally {
    reloading.value = false
  }
}

// ── 指标行（口径与旧「曲库管家·推送页」一致，别再造第三份口径）──
const metrics = computed(() => {
  const rows = subscriptions.value
  return [
    { label: '订阅', value: rows.length, dot: 'bg-[var(--ys-text-faint)]' },
    { label: '自动下载', value: rows.filter((r) => r.download).length, dot: 'bg-emerald-600' },
    { label: '同步飞牛', value: rows.filter((r) => r.fnos).length, dot: 'bg-emerald-600' },
    { label: '待下载', value: rows.reduce((n, r) => n + r.pendingCount, 0), dot: 'bg-amber-500' },
  ]
})

// ── 三步引导（判据在 services/subscribe.js 的 pushGuideSteps，纯函数有单测）──
const pushGuideSteps = computed(() =>
  pushGuideStepsOf(subscriptions.value, {
    apiSourceCount: apiSourceCount.value,
    scanIntervalMinutes: subscriptions.value[0]?.intervalMinutes || SUBSCRIBE_INTERVAL_MINUTES,
  }),
)
const pushGuideDone = computed(() => pushGuideDoneCount(pushGuideSteps.value))
const pushGuideAllDone = computed(
  () => pushGuideSteps.value.length > 0 && pushGuideDone.value === pushGuideSteps.value.length,
)
const pushGuideCollapsed = ref(loadBool('push_guide_hidden', false))

function hidePushGuide() {
  pushGuideCollapsed.value = true
  savePref('push_guide_hidden', '1')
}
function openPushGuide() {
  pushGuideCollapsed.value = false
  savePref('push_guide_hidden', '0')
}

/** 步骤卡按钮：跳去做这件事的地方（新框架下 tab 跳转 = navigateTo 视图 + 分段） */
function runGuideAction(step) {
  const to = step?.action?.to
  if (!to) return
  if (to.kind === 'view') navigateTo(to.name)
  else if (to.kind === 'create') openCreate()
  else if (to.kind === 'tab') navigateTo(to.name, to.sub)
}

// ── 全部执行（批量，串行）──
//
// issue #6 要的「一键执行」：把所有开着能力位的订阅挨个跑一遍，用户不用一行一行点。
//
// 依次等待每条订阅的提交响应，限制这一层的并发请求数量。
// 实现上还有一条：`runRow` 的 `busyKey` 只管「同一行不许点两次」，它**不是**并发闸门 ——
// 全部 Promise.all 放出去就是真的几十个请求同时到后端，所以串行只能在这一层做。
//
// runRow 只等待后端接受请求，发现与下载仍异步执行。因此停止只拦后续提交，
// 已接受的后台任务继续运行；汇总提示也必须说「已提交」，不能声称已下载完成。

const runAllBusy = ref(false)
/** 已跑完几条（含失败）；执行中显示为「执行中 已完成+1/总数」 */
const runAllDone = ref(0)
const runAllTotal = ref(0)
const runAllFail = ref(0)
/** 用户点过停止：当前这条跑完就不再开下一条（也用来自锁停止按钮） */
const runAllStopRequested = ref(false)

/** 两个能力位至少开一个的行才跑得动（都没开的话 runRow 会直接拒绝） */
const runnableRows = computed(() => subscriptions.value.filter((r) => r.download || r.fnos))

const runAllText = computed(() => {
  if (runAllBusy.value) {
    return `执行中 ${Math.min(runAllDone.value + 1, runAllTotal.value)}/${runAllTotal.value}`
  }
  const n = runnableRows.value.length
  return n ? `全部执行（${n}）` : '全部执行'
})

/** 悬停说明：禁用时尤其要写清「为什么点不了」，否则灰按钮等于没反馈 */
const runAllTitle = computed(() => {
  if (runAllBusy.value) return '正在逐条提交订阅。点「停止」会在当前请求返回后停止提交，已开始的后台任务会继续'
  const n = runnableRows.value.length
  if (!n) {
    return subscriptions.value.length
      ? '下面的订阅都没有开启「下载到本地曲库」或「同步到飞牛歌单」，没有可执行的动作'
      : '还没有订阅，先点「新建订阅」'
  }
  return `依次执行这 ${n} 条订阅：勾了下载的会下载，勾了同步的会推送`
})

function stopRunAll() {
  runAllStopRequested.value = true
}

async function runAll() {
  if (runAllBusy.value || !runnableRows.value.length) return
  // 先把这一批的 key 拍下来。跑的过程中引擎会自己 reload（runRow 里排的 5 秒延时），
  // subscriptions 是 computed 重建出来的**新对象**，抓着旧行引用会读到过期的能力位开关。
  const keys = runnableRows.value.map((r) => r.key)
  runAllBusy.value = true
  runAllStopRequested.value = false
  runAllDone.value = 0
  runAllFail.value = 0
  runAllTotal.value = keys.length
  const failed = []
  try {
    await submitSubscriptionBatch({
      keys,
      findRow: (key) => subscriptions.value.find((r) => r.key === key),
      runRow,
      shouldStop: () => runAllStopRequested.value,
      onResult(row, res) {
        runAllDone.value += 1
        if (!res.ok) {
          runAllFail.value += 1
          failed.push(`${row.name}：${res.error || '未知错误'}`)
          console.warn('[订阅·全部执行] 失败：', row.name, res.error)
        }
      },
    })
  } finally {
    runAllBusy.value = false
    const done = runAllDone.value
    const okCount = done - runAllFail.value
    // 停止只可能停在中间：跑完最后一条再点停止不算「没跑完」
    const stoppedShort = runAllStopRequested.value && done < runAllTotal.value
    if (stoppedShort) {
      flashWarn(`已停止提交，已处理 ${done}/${runAllTotal.value}${runAllFail.value ? `（已提交 ${okCount} 条，请求失败 ${runAllFail.value} 条）` : ''}；已开始的后台任务会继续`)
    } else if (runAllFail.value) {
      // 逐条失败原因已经被 runRow 的 fail 提示 + 日志记过，这里给「汇总口径」，
      // 顺手把行名与原因拼进日志（scope 给了才写日志，见 services/feedback.js）
      flashWarn(`已提交 ${okCount} 条，请求失败 ${runAllFail.value} 条`, {
        scope: '订阅全部执行',
        detail: failed.join('；'),
      })
    } else {
      flashOk(`已提交 ${done} 条订阅，发现与下载进度请看各行状态`)
    }
    // 列表刷新**故意不在这里做**：runRow 每条都排了「5 秒后 loadMonitors/loadPushTasks/
    // loadPushRuns + autoFillPending」，最后一条的定时器覆盖到的正是最终状态，
    // 这里再补一次就是同一批数据刷两遍（issue 里的要求是「和单条一致」）。
  }
}

// ── 行状态 ──
function rowBusy(row) {
  return !!busyKey.value && busyKey.value.startsWith(`${row.key}:`)
}

function intervalText(minutes) {
  const m = Number(minutes || 0)
  if (!m) return '仅手动'
  if (m % 10080 === 0) return `${m / 10080} 周`
  if (m % 1440 === 0) return `${m / 1440} 天`
  if (m % 60 === 0) return `${m / 60} 小时`
  return `${m} 分钟`
}

// ── 卡片上的一行灰字 / 一颗状态 chip（2026-10-30 卡片瘦身）──
//
// 原来卡片里铺了四段灰字（间隔 / 飞牛歌单 / 上次发现 / 同步失败）和三颗常驻 chip，
// 一条订阅占三行高度、一屏只看得下两条。现在把零碎状态压成：
//   · 一行灰字 = 间隔 · 歌单 · 上次发现（异常时补原因）
//   · 至多一颗中性 chip = 其余状态的一句话概括（详情在 title 里）
/** 「上次发现」：今天 / 昨天 / MM-DD，省掉年份和秒 —— 用户关心的是「多久之前」 */
function shortWhen(iso) {
  if (!iso) return ''
  const d = new Date(String(iso).replace(' ', 'T'))
  if (Number.isNaN(d.getTime())) return String(iso).slice(0, 16).replace('T', ' ')
  const now = new Date()
  const day = (x) => `${x.getFullYear()}-${x.getMonth()}-${x.getDate()}`
  const t = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  if (day(d) === day(now)) return `今天 ${t}`
  const y = new Date(now)
  y.setDate(y.getDate() - 1)
  if (day(d) === day(y)) return `昨天 ${t}`
  return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${t}`
}

/**
 * 一行灰字：间隔 · 歌单 · 上次发现 · 状态。
 * `withError=true` 时把失败原因接在末尾（给 title 用）；卡片上那条省略原因 ——
 * 原因可能很长，卡片里已经有「同步失败」这颗 chip，细节放悬停即可。
 */
function rowSummary(row, withError = true) {
  const parts = [row.intervalMinutes ? `每 ${intervalText(row.intervalMinutes)}` : '仅手动检查']
  if (row.targetTitle) parts.push(`歌单「${row.targetTitle}」`)
  if (row.lastRunAt) parts.push(`上次发现 ${shortWhen(row.lastRunAt)}`)
  if (row.lastError) parts.push(withError ? `同步失败：${row.lastError}` : '同步失败')
  if (!row.download && !row.fnos) parts.push('两侧都已停止')
  return parts.join(' · ')
}

/**
 * 中性 chip 的一句话：把原来那堆 chip（还没开始追新 / 飞牛缺 N / 已删不补 N /
 * 已恢复 N / 已停止）压成一颗。没有要说的就返回空串（不占位）。
 */
function rowNote(row) {
  if (row.hasDownload && !row.baselineDone) return '首次检查未完成'
  if (row.missingCount) return `在线补显 ${row.missingCount} 首`
  if (row.removedCount) return `已删不补 ${row.removedCount}`
  if (row.revivedCount) return `已恢复 ${row.revivedCount}`
  return ''
}

/** chip 的悬停说明：把被压缩掉的细节还回来 */
function rowNoteTitle(row) {
  if (row.hasDownload && !row.baselineDone) return '第一次检查还没跑完。跑完就会开始记录「以后新增了哪些歌」'
  if (row.missingCount)
    return `有 ${row.missingCount} 首本地曲库还没有，已在飞牛歌单里按在线显示（点「待下载」可补到本地）`
  if (row.removedCount) {
    const list = (row.removedTitles || []).join('\n')
    return `这些歌你从飞牛歌单里删过，同步时不会再自动加回：\n${list || `${row.removedCount} 首`}`
  }
  if (row.revivedCount) return '你自己又把这些歌加回歌单了，已恢复成正常曲目'
  return ''
}

/** 「这个能力位**能不能**切」的悬停说明（2026-11-01：卡片标签改成可点开关） */
function capToggleTitle(row, which) {
  const has = which === 'download' ? row.hasDownload : row.hasFnos
  const on = which === 'download' ? row.download : row.fnos
  const label = which === 'download' ? '下载到本地曲库' : '同步到飞牛歌单'
  if (!has) {
    // 没有这一侧的任务：来源认得出就能就地补建，认不出才只能删掉重建
    if (canCreateFromRow(row)) {
      return which === 'download'
        ? `点一下开启：给这条订阅补建「下载」，之后每轮发现的新歌自动下到本地曲库（立刻就能用，不用删掉重建）`
        : `点一下开启：给这条订阅补建同步任务，已有歌曲引用曲库文件，其他可播歌曲写入在线条目`
    }
    return which === 'download'
      ? `${label}：这条订阅没有下载任务，无法在这里开启。删掉后到「新建订阅」里勾上它`
      : `${label}：这条订阅没有推送任务，无法在这里开启。删掉后到「新建订阅」里勾上它`
  }
  if (on) {
    // 「停止」一律两侧一起停（subscribe.js setCapability 的既有语义），文案必须说实话
    return `点一下关闭：停止这条订阅的追新（下载与推送一起停）。已下载的文件、飞牛歌单都保留`
  }
  return which === 'download'
    ? `点一下开启：每轮发现的新歌自动下到本地曲库（音质与每次数量在「设置」里改）`
    : `点一下开启：已有歌曲引用曲库文件，其他可播歌曲写入在线条目`
}

/** 这条订阅还能不能「从界面上再建出缺的那一侧」（来源认得出 + 拿得到链接或 id） */
function canCreateFromRow(row) {
  return !!row && !!row.canCreate
}

/**
 * 给一条已有订阅补建缺失的一侧（下载 / 推送）。
 *
 * 走的是与「新建订阅」完全同一条链路（subscribePlaylist：先建监控、再建推送），
 * 只是不需要用户再填一遍来源 —— row 里已经有 link / id / source / name 了。
 * 间隔沿用这条订阅原来的间隔，音质/上限等细节保存设置时再落。
 *
 * @returns {Promise<boolean>} 是否成功（失败已经在提示里说清楚了）
 */
async function createMissingCapability(row, which) {
  const label = which === 'download' ? '下载到本地曲库' : '同步到飞牛歌单'
  busyKey.value = `${row.key}:cap:create`
  try {
    const res = await subscribePlaylist({
      link: row.link,
      id: row.id,
      source: row.source,
      name: row.name,
      wantDownload: which === 'download',
      wantFnos: which === 'fnos',
      intervalMinutes: row.intervalMinutes || SUBSCRIBE_INTERVAL_MINUTES,
    })
    if (!res?.ok) {
      flashFail(res?.error || `开启「${label}」失败`)
      return false
    }
    await reloadAll()
    flashOk(`已开启「${label}」`)
    return true
  } catch (e) {
    flashFail(`开启「${label}」失败`, { detail: describeError(e) })
    return false
  } finally {
    busyKey.value = ''
  }
}

/**
 * 点卡片上的能力位标签 = 切这个能力位（2026-11-01 用户：「按钮怎么划线没法点击」）。
 *
 * 语义完全交给 services/subscribe.js 的 setCapability：
 *   · 开启 → 只开点的那一侧（「只下载、不同步飞牛」是合理诉求）；
 *   · 关闭 → 两侧一起停（否则界面看不出另一侧还在跑）。
 * 成功后让引擎重新拉一遍，卡片上的圆点/划线立刻跟着变。
 */
async function toggleCapability(row, which) {
  if (!row || busyKey.value || runAllBusy.value) return
  const has = which === 'download' ? row.hasDownload : row.hasFnos
  const on = which === 'download' ? row.download : row.fnos
  // 这一侧压根没有任务：来源认得出就就地补建（不用删掉重建），认不出就只能提示
  if (!has) {
    if (canCreateFromRow(row)) await createMissingCapability(row, which)
    return
  }
  const label = which === 'download' ? '下载到本地曲库' : '同步到飞牛歌单'
  busyKey.value = `${row.key}:cap:${which}`
  try {
    await setCapability(row, which, !on)
    await reloadAll()
    if (!on) flashOk(`已开启「${label}」`)
    else flashWarn(`已停止这条订阅（下载与推送一起停），记录和已下载的文件都保留`)
  } catch (err) {
    flashFail(`${which === 'download' ? '切换下载' : '切换推送'}失败`, { detail: describeError(err) })
  } finally {
    busyKey.value = ''
  }
}

// ── 行内设置（一次只展开一行）──
const expandedKey = ref('')
const editForm = ref({
  quality: 'lossless', max_downloads: 30, exclude_kw: '', embed: true,
  target_title: '', sync_cover: true, retention_mode: 'keep', retention_days: 0,
  interval_minutes: SUBSCRIBE_INTERVAL_MINUTES,
})
const batchOptions = [10, 30, 50, 100]
const intervalOptions = [
  { label: '手动', value: 0 },
  { label: '1 小时', value: 60 },
  { label: '6 小时', value: SUBSCRIBE_INTERVAL_MINUTES },
  { label: '每天', value: 1440 },
  { label: '每周', value: 10080 },
]

function toggleExpand(row) {
  if (expandedKey.value === row.key) {
    expandedKey.value = ''
    return
  }
  expandedKey.value = row.key
  const mon = row.monitors[0] || {}
  const task = row.tasks[0] || {}
  editForm.value = {
    wantDownload: !!row.download,
    wantFnos: !!row.fnos,
    quality: mon.quality || 'lossless',
    max_downloads: mon.max_downloads ?? 30,
    exclude_kw: mon.exclude_kw || '',
    embed: mon.embed !== false,
    target_title: task.target_title || '',
    sync_cover: task.sync_cover !== false,
    retention_mode: task.retention_mode || 'keep',
    retention_days: task.retention_days || 0,
    interval_minutes: row.intervalMinutes || SUBSCRIBE_INTERVAL_MINUTES,
  }
}

/** 引擎的 saveRowSettings 要 (row, 表单值)；保存成功后收起这一行 */
async function onSaveSettings(row) {
  // 先创建缺失且勾选的一侧，再保存各侧的开关与设置。
  const wantD = !!editForm.value.wantDownload
  const wantF = !!editForm.value.wantFnos
  if (!wantD && !wantF) {
    flashWarn('请至少留一项：下载到本地曲库 / 同步到飞牛歌单')
    return
  }
  if (!row.hasDownload && wantD) {
    const r = await createMissingCapability(row, 'download')
    if (!r) return
  }
  if (!row.hasFnos && wantF) {
    const r = await createMissingCapability(row, 'fnos')
    if (!r) return
  }
  const ok = await saveRowSettings(row, editForm.value)
  if (ok) expandedKey.value = ''
}

// ── 订阅任务多选 + 批量删除（用户 2026-10-25）──
//
// 「列表增加卡片点击，多选，右上角展示删除」：
// 选择态是一个显式开关（工具栏「多选」），进了选择态才出现勾选框与删除按钮 ——
// 常驻勾选框会让每张卡片都多一个用不到的小方框，而删除是低频危险动作。
// 状态只存 row.key（不是下标），列表轮询刷新后勾选仍然对得上。
const subSelectMode = ref(false)
const subSelected = ref(new Set())
const subDeleting = ref(false)
const subAllSelected = computed(() =>
  subscriptions.value.length > 0 && subscriptions.value.every((r) => subSelected.value.has(r.key)))

/** 进入多选：顺手收起已展开的设置行 —— 多选态点卡片是「勾选」，不是「展开」 */
function enterSubSelect() {
  subSelectMode.value = true
  expandedKey.value = ''
}

function exitSubSelect() {
  subSelectMode.value = false
  subSelected.value = new Set()
}

function toggleSubSelect(key) {
  resetRemoveArm()
  const next = new Set(subSelected.value)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  subSelected.value = next
}

function toggleAllSubs() {
  resetRemoveArm()
  subSelected.value = subAllSelected.value
    ? new Set()
    : new Set(subscriptions.value.map((r) => r.key))
}

/**
 * 整卡点击。用户要求「与文件里已有的交互保持一致」，所以：
 * - 平时 = 展开/收起这一行的设置（原来只有「设置」按钮能点，整张卡片点不动）；
 * - 多选态 = 勾选/取消这一条订阅。
 * 卡片内部的按钮、输入框、药丸按钮一律放过（否则点「立即执行」会顺带把设置面板折叠、
 * 或者把用户没想勾的订阅勾上）。
 */
function onSubCardClick(row, ev) {
  const el = ev?.target
  if (el && typeof el.closest === 'function' && el.closest('button, a, input, select, textarea, label')) return
  if (subSelectMode.value) toggleSubSelect(row.key)
  else toggleExpand(row)
}

/**
 * 批量删除选中的订阅。走的就是行内单删那条既有路径 ——
 * 两侧记录各删各的（MonitorAPI.remove / PushAPI.deleteTask），
 * 已下载的文件、飞牛歌单里的歌都不动（与 removeRow 的语义一致）。
 * 一条失败不影响其它条，最后按成功/失败分别回报，不静默。
 */
async function batchRemoveRows() {
  if (subDeleting.value) return
  if (runAllBusy.value) { flashWarn('全部执行进行中，跑完再删'); return }
  const rows = subscriptions.value.filter((r) => subSelected.value.has(r.key))
  if (!rows.length) { flashWarn('还没有勾选订阅'); return }
  const selectionKey = rows.map((row) => row.key).sort().join('|')
  if (removeArmKey.value !== '__batch__' || batchArmSelection.value !== selectionKey) {
    resetRemoveArm()
    removeArmKey.value = '__batch__'
    batchArmSelection.value = selectionKey
    removeArmTimer = setTimeout(resetRemoveArm, 5000)
    return
  }
  resetRemoveArm()
  batchArmSelection.value = ''

  subDeleting.value = true
  let okCount = 0
  const failed = []
  try {
    for (const row of rows) {
      try {
        const jobs = []
        for (const m of row.monitors) jobs.push(MonitorAPI.remove(m.id))
        for (const t of row.tasks) jobs.push(PushAPI.deleteTask(t.id))
        await Promise.all(jobs)
        okCount++
      } catch (e) {
        failed.push(`${row.name}：${flashErrorText('删除订阅', e)}`)
      }
    }
    subSelected.value = new Set()
    if (failed.length) {
      flashFail(`已删除 ${okCount} 条，失败 ${failed.length} 条`, { scope: '批量删除订阅', detail: failed.join('；') })
    } else {
      flashOk(`已删除 ${okCount} 条订阅`)
    }
    // 先按后端的账刷新，再决定要不要退出多选态：全删光了就没得选了，直接退出
    await reloadAll()
    if (!subscriptions.value.length) exitSubSelect()
  } finally {
    subDeleting.value = false
  }
}

// ── 新建订阅弹窗 ──
const showCreate = ref(false)
const creating = ref(false)
const createError = ref('')
const form = ref({
  name: '', links: '', interval: SUBSCRIBE_INTERVAL_MINUTES,
  wantDownload: true, wantFnos: true,
  sourceMode: 'link',
  provider: 'netease',
  sourceValue: '',
})

const canCreateSubscription = computed(() => {
  if (!form.value.name.trim()) return false
  if (form.value.sourceMode === 'account') return !!form.value.sourceValue
  return !!form.value.links.trim()
})

/** 打开弹窗（飞牛没连上时默认不勾「同步飞牛」，别让用户建一个建不成的） */
function openCreate() {
  form.value.name = ''
  form.value.links = ''
  form.value.interval = SUBSCRIBE_INTERVAL_MINUTES
  form.value.wantDownload = true
  form.value.wantFnos = fnosConnected.value
  form.value.sourceMode = 'link'
  form.value.provider = 'netease'
  form.value.sourceValue = ''
  createError.value = ''
  showCreate.value = true
}

// 账号来源（歌单 / 每日推荐）：没有可粘贴的公开链接，只能同步飞牛
const accountSources = ref([])
const sourcesLoading = ref(false)
const sourcesError = ref('')

async function loadAccountSources(provider) {
  sourcesLoading.value = true
  sourcesError.value = ''
  accountSources.value = []
  try {
    const res = await PushAPI.sources(provider)
    accountSources.value = res?.data?.sources || []
    if (accountSources.value.length) {
      form.value.sourceValue = accountSources.value[0].kind + ':' + accountSources.value[0].id
    }
  } catch (e) {
    sourcesError.value = fail('读取账号歌单', e)
  } finally {
    sourcesLoading.value = false
  }
}

function setSourceMode(m) {
  form.value.sourceMode = m
  if (m === 'account') {
    form.value.wantDownload = false
    if (!accountSources.value.length) loadAccountSources(form.value.provider)
  }
}

function changeProvider(p) {
  form.value.provider = p
  loadAccountSources(p)
}

async function createSubscription() {
  if (form.value.sourceMode === 'account') return createAccountSubscription()

  const name = form.value.name.trim()
  const links = form.value.links.split('\n').map((s) => s.trim()).filter(Boolean)
  if (!name) { createError.value = '请填写订阅名称'; return }
  if (!links.length) { createError.value = '请至少填写一个歌单链接'; return }
  if (!form.value.wantDownload && !form.value.wantFnos) {
    createError.value = '请至少选一项：下载到本地曲库 / 同步到飞牛歌单'
    return
  }

  creating.value = true
  createError.value = ''
  try {
    const { okList, failList } = await createLinkSubscriptions({
      name, links,
      wantDownload: form.value.wantDownload,
      wantFnos: form.value.wantFnos,
      interval: form.value.interval,
    })
    if (failList.length) {
      // 引擎已汇总提示「部分成功」，这里把第一条失败原因摆进弹窗
      createError.value = failList[0]
      return
    }
    flashOk(okList[0]?.message || '已订阅')
    showCreate.value = false
    form.value.links = ''
    form.value.name = ''
  } finally {
    creating.value = false
  }
}

async function createAccountSubscription() {
  const name = form.value.name.trim()
  if (!name) { createError.value = '请填写订阅名称'; return }
  creating.value = true
  createError.value = ''
  try {
    const res = await createAccountTask({
      name,
      provider: form.value.provider,
      sourceValue: form.value.sourceValue,
      interval: form.value.interval,
    })
    if (!res.ok) {
      createError.value = res.error || '创建失败'
      return
    }
    flashOk(res.message || '已订阅')
    showCreate.value = false
    form.value.name = ''
  } finally {
    creating.value = false
  }
}

// ── 飞牛同步历史：先读结果，管理动作按需出现 ──
const pushRunViews = computed(() => pushRuns.value.map(summarizePushRun))
const pushRunOnlyAttention = ref(false)
const visiblePushRuns = computed(() => pushRunOnlyAttention.value
  ? pushRunViews.value.filter((r) => r.attention) : pushRunViews.value)
// 同一订阅反复出现一模一样的结果（典型：每天定时跑一次、每天同一条失败），
// 列表里折叠成一行并标出连续次数与最早一次 —— 否则「最近 14 次」全是同一条错误。
// 管理模式下不折叠，因为勾选要落到具体记录上。
const pushRunCollapsed = computed(() => {
  const list = visiblePushRuns.value
  if (pushRunManage.value) return list.map((r) => ({ ...r, repeat: 1 }))
  const out = []
  for (const r of list) {
    const sig = `${r.name}|${r.status}|${r.tone}|${r.summary}`
    const prev = out[out.length - 1]
    if (prev && prev.sig === sig) {
      prev.repeat += 1
      prev.since = r.time.text
      continue
    }
    out.push({ ...r, sig, repeat: 1, since: r.time.text })
  }
  return out
})
// 需要关注的行数按「折叠后」算：14 条同样的失败只算 1 件要处理的事。
const pushRunAttentionRows = computed(() => pushRunCollapsed.value.filter((r) => r.attention).length)
const expandedRunId = ref('')
const pushRunManage = ref(false)
const pushRunSelected = ref(new Set())
const allPushRunsSelected = computed(() =>
  visiblePushRuns.value.length > 0 && visiblePushRuns.value.every((r) => pushRunSelected.value.has(r.id)))

function pushRunToneClass(tone) {
  return tone === 'failed' ? 'bg-rose-50 text-rose-700'
    : tone === 'warning' ? 'bg-amber-50 text-amber-800' : 'bg-green-100 text-green-800'
}

// 详情分组的配色：改动用绿色、需要留意的用琥珀色、其余（无效果 / 已存在 / 统计）走弱化色。
function runGroupTitleClass(tone) {
  if (tone === 'change') return 'text-emerald-700'
  if (tone === 'warn') return 'text-amber-800'
  return 'text-[var(--ys-text-muted)]'
}
function runGroupLineClass(tone) {
  if (tone === 'change') return 'text-[var(--ys-text-secondary)]'
  if (tone === 'warn') return 'text-amber-800'
  return 'text-[var(--ys-text-muted)]'
}
function runGroupDotClass(tone) {
  if (tone === 'change') return 'bg-emerald-600'
  if (tone === 'warn') return 'bg-amber-600'
  return 'bg-[var(--ys-line-strong)]'
}
function setPushRunFilter(onlyAttention) {
  pushRunOnlyAttention.value = onlyAttention
  // 切换筛选时清除选中，避免删除当前列表不可见的记录。
  setPushRunSelection(new Set())
}
function togglePushRunManage() {
  pushRunManage.value = !pushRunManage.value
  setPushRunSelection(new Set())
}
function setPushRunSelection(ids) {
  pushRunSelected.value = ids
  resetClearArm()
}
function togglePushRunSelect(id) {
  const next = new Set(pushRunSelected.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  setPushRunSelection(next)
}
function toggleAllPushRuns() {
  setPushRunSelection(allPushRunsSelected.value
    ? new Set() : new Set(visiblePushRuns.value.map((r) => r.id)))
}
function onPushRunClick(run, event) {
  if (!pushRunManage.value || clearingRuns.value || event.target?.closest?.('button, input, label, a')) return
  togglePushRunSelect(run.id)
}
function subscriptionForRun(run) {
  return subscriptions.value.find((row) => row.tasks.some((task) => String(task.id) === run.taskId))
}
async function openRunSubscription(run) {
  const row = subscriptionForRun(run)
  if (!row) { flashWarn('这条订阅已不存在，历史记录仍然保留'); return }
  if (expandedKey.value !== row.key) toggleExpand(row)
  await nextTick()
  document.getElementById(`subscription-${row.key}`)?.scrollIntoView({ behavior: 'smooth', block: 'center' })
}
watch(visiblePushRuns, (runs) => {
  const ids = new Set(runs.map((r) => r.id))
  const selected = new Set([...pushRunSelected.value].filter((id) => ids.has(id)))
  if (selected.size !== pushRunSelected.value.size) setPushRunSelection(selected)
  if (expandedRunId.value && !ids.has(expandedRunId.value)) expandedRunId.value = ''
  if (!pushRuns.value.length && pushRunManage.value) togglePushRunManage()
})

/**
 * 清除同步历史（用户 2026-10-25：「修复一键清除记录按钮」）。
 *
 * 原来坏在哪（curl 实测 http://127.0.0.1:8900/api/push/runs）：
 *  - 后端 `clearPushRuns` 的 body 是 `{"ids":[]string}`（backend/pkg/api/push.go），
 *    而这里「清除选中」把 `r.id`（数字）直接传过去 → `[12,13]` 解不进 []string，
 *    Go 那边只把切片长度拉到 1 就报错，落下来是 `[""]`，解析不出 id → **removed: 0**，
 *    接口 200 正常返回。于是界面弹一句「已清除 0 条同步历史」，一条没删 —— 就是
 *    「点了没反应」。实测：`{"ids":[12]}` → removed:0；`{"ids":["12"]}` → removed:1；
 *    `{"ids":[]}` → 全清。
 *  - 而且旧逻辑不看返回值：删到 0 条也报成功；失败只有引擎层的 toast，列表不刷新。
 *
 * 现在：id 一律 String() 再传（后端本就是 []string）；用后端回的 removed 数回报
 * 「已清除 N 条」；0 条明确说没删到；失败给错误提示并仍然刷新列表（否则界面上
 * 还挂着已经不存在的历史）。清完立刻按后端的账刷新，不信本地猜的。
 */
const clearingRuns = ref(false)

// 删除订阅采用与清除历史一致的就地两步确认，兼容禁用 allow-modals 的 WebView。
const removeArmKey = ref('')
const batchArmSelection = ref('')
let removeArmTimer = 0
function resetRemoveArm() {
  removeArmKey.value = ''
  batchArmSelection.value = ''
  clearTimeout(removeArmTimer)
}
function requestRemoveRow(row) {
  if (subDeleting.value || runAllBusy.value) return
  batchArmSelection.value = ''
  if (removeArmKey.value !== row.key) {
    resetRemoveArm()
    removeArmKey.value = row.key
    removeArmTimer = setTimeout(resetRemoveArm, 5000)
    return
  }
  resetRemoveArm()
  removeRow(row, true)
}

/**
 * 两步确认（取代 window.confirm）。
 *
 * 用户 2026-11-25 报「飞牛同步里的一键清除记录失效了」。查下来功能本身是通的
 * （DELETE /api/push/runs 实测 returned removed>0），失效的是**确认这一步**：
 * 应用在飞牛面板/手机 WebView 里以 iframe 运行，没有 allow-modals 时
 * window.confirm 会被静默吞掉并直接返回 false —— 点一下什么都不会发生，
 * 看着就是「按钮坏了」。全站其它地方（如日志清空）早就换成两步确认了，
 * 第一次点进入确认状态，5 秒后自动还原。第二次点才清除。
 */
const clearArm = ref('')       // '' | 'all' | 'sel'
let clearArmTimer = 0
function resetClearArm() {
  clearArm.value = ''
  clearTimeout(clearArmTimer)
}
function armClear(scope) {
  resetClearArm()
  clearArm.value = scope
  clearArmTimer = setTimeout(resetClearArm, 5000)
}

async function clearPushRuns(ids) {
  if (clearingRuns.value) return
  const list = (ids || []).map((v) => String(v))
  const total = pushRuns.value.length
  const n = list.length
  resetClearArm()
  if (!n && !total) { flashWarn('没有可清除的同步历史'); return }

  clearingRuns.value = true
  try {
    const res = await PushAPI.clearRuns(list)
    const removed = Number(res?.data?.removed ?? 0) || 0
    pushRunSelected.value = new Set()
    expandedRunId.value = ''
    await loadPushRuns()
    if (!pushRuns.value.length) pushRunManage.value = false
    if (removed > 0) flashOk(`已清除 ${removed} 条同步历史`)
    else flashWarn('后端没有删除任何记录 —— 列表可能已被清空，已刷新')
  } catch (e) {
    flashFail(flashErrorText('清除同步历史', e))
    try { await loadPushRuns() } catch { /* 刷新也失败就不再叠一条提示，上一条已经说了原因 */ }
  } finally {
    clearingRuns.value = false
  }
}

onMounted(() => {
  // 引擎的 start() 由 App.vue 常驻调用；这里只补历史列表（辅助信息，轻拉一次）
  loadPushRuns()
})
onBeforeUnmount(() => { clearTimeout(clearArmTimer); clearTimeout(removeArmTimer) })
</script>
