import { apiRequest } from "../utils/api.js";

var template = `
<div v-if="visible" class="share-dialog-overlay" @click.self="close" tabindex="-1">
    <div class="share-dialog" role="dialog" aria-modal="true" aria-labelledby="share-dialog-title">
        <header class="share-dialog-header">
            <h2 id="share-dialog-title">分享书签</h2>
            <button type="button" class="share-dialog-close" aria-label="Close" @click="close">&times;</button>
        </header>

        <p class="share-dialog-bookmark" :title="bookmark ? bookmark.URL : ''">{{ bookmark ? bookmark.Title : '' }}</p>

        <section class="share-create-panel">
            <label class="share-field">
                <span>访问密码（留空表示任何人可访问）</span>
                <input type="password" v-model="password" maxlength="72" autocomplete="new-password"
                       placeholder="可选：设置访客访问密码">
            </label>

            <label class="share-field">
                <span>链接有效期</span>
                <select v-model="ttlPreset">
                    <option value="0">永久有效</option>
                    <option value="3600">1 小时</option>
                    <option value="86400">1 天</option>
                    <option value="604800">7 天</option>
                    <option value="2592000">30 天</option>
                </select>
            </label>

            <button type="button" class="share-primary-button" :disabled="loading" @click="createShare">
                {{ loading ? '正在创建…' : '生成公开分享链接' }}
            </button>
            <p v-if="actionError" class="share-error" role="alert">{{ actionError }}</p>
        </section>

        <section class="share-list-panel">
            <h3>已有分享（{{ shares.length }}）</h3>
            <p v-if="!shares.length && !loading" class="share-empty">还没有分享链接。创建后，访客只能看到这条书签的归档内容。</p>

            <article v-for="share in shares" :key="share.ID" class="share-item" :class="{ 'is-revoked': !share.Active }">
                <div class="share-meta-row">
                    <span class="share-badge" :class="share.Active ? 'share-badge-active' : 'share-badge-revoked'">
                        {{ share.Active ? '有效' : '已撤销' }}
                    </span>
                    <span>{{ share.HasPassword ? '密码保护' : '无需密码' }}</span>
                    <span>有效期至：{{ formatTime(share.ExpiresAt) }}</span>
                </div>

                <div class="share-url-row">
                    <input type="text" readonly :value="share.URL" @focus="$event.target.select()" aria-label="Share URL">
                    <button type="button" class="share-copy-button" @click="copyUrl(share.URL, share.ID)">复制</button>
                </div>

                <div class="share-item-actions">
                    <button v-if="share.Active" type="button" class="share-danger-button" @click="revokeShare(share)">
                        {{ confirmRevokeId === share.ID ? '再次点击确认撤销' : '撤销链接' }}
                    </button>
                    <span v-if="copiedId === share.ID" class="share-copied-hint">链接已复制</span>
                </div>
            </article>
        </section>
    </div>
</div>`;

export default {
	name: "ShareDialog",
	template: template,
	data() {
		return {
			visible: false,
			loading: false,
			actionError: "",
			bookmark: null,
			shares: [],
			password: "",
			ttlPreset: "86400",
			copiedId: 0,
			confirmRevokeId: 0,
			confirmTimer: null,
		};
	},
	beforeDestroy() {
		if (this.confirmTimer) clearTimeout(this.confirmTimer);
	},
	methods: {
		resolveUrl(path) {
			return new URL(path, document.baseURI).toString();
		},
		async open(bookmark) {
			this.bookmark = bookmark;
			this.visible = true;
			this.actionError = "";
			this.password = "";
			this.ttlPreset = "86400";
			this.shares = [];
			this.confirmRevokeId = 0;
			await this.loadShares();
		},
		close() {
			this.visible = false;
			this.actionError = "";
		},
		formatTime(value) {
			if (!value) return "永久";
			const date = new Date(value);
			if (Number.isNaN(date.getTime())) return value;
			return date.toLocaleString();
		},
		async loadShares() {
			if (!this.bookmark) return;
			try {
				const result = await apiRequest(
					this.resolveUrl(
						`api/v1/bookmarks/${this.bookmark.ID}/shares?limit=500`,
					),
				);
				this.shares = (result && (result.Items || result.items)) || [];
			} catch (err) {
				this.actionError = err.message || "无法加载分享列表";
			}
		},
		async createShare() {
			if (!this.bookmark || this.loading) return;
			this.loading = true;
			this.actionError = "";
			try {
				const payload = {};
				if (this.password) payload.password = this.password;
				const ttlSeconds = Number(this.ttlPreset);
				if (ttlSeconds > 0) payload.expires_in_seconds = ttlSeconds;

				const share = await apiRequest(
					this.resolveUrl(`api/v1/bookmarks/${this.bookmark.ID}/shares`),
					{
						method: "POST",
						body: JSON.stringify(payload),
					},
				);
				this.shares.unshift(share);
				this.password = "";
				this.copiedId = share.ID;
				setTimeout(() => {
					if (this.copiedId === share.ID) this.copiedId = 0;
				}, 2000);
				await this.copyUrl(share.URL, share.ID, true);
			} catch (err) {
				this.actionError = err.message || "创建分享失败";
			} finally {
				this.loading = false;
			}
		},
		async copyUrl(url, id, silent) {
			try {
				await navigator.clipboard.writeText(url);
				this.copiedId = id;
				if (!silent) {
					setTimeout(() => {
						if (this.copiedId === id) this.copiedId = 0;
					}, 2000);
				}
			} catch (err) {
				window.prompt("请手动复制分享链接：", url);
			}
		},
		async revokeShare(share) {
			if (this.confirmRevokeId !== share.ID) {
				this.confirmRevokeId = share.ID;
				if (this.confirmTimer) clearTimeout(this.confirmTimer);
				this.confirmTimer = setTimeout(() => {
					this.confirmRevokeId = 0;
				}, 3000);
				return;
			}

			try {
				await apiRequest(this.resolveUrl(`api/v1/shares/${share.ID}`), {
					method: "DELETE",
				});
				share.Active = false;
				share.RevokedAt = new Date().toISOString();
				this.confirmRevokeId = 0;
			} catch (err) {
				this.actionError = err.message || "撤销分享失败";
			}
		},
	},
};
