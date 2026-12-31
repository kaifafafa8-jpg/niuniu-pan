import { ref } from 'vue'
import { loader } from './api'

// What this user has bought: the folders of paid posts, the latest first. down: taken down since. The KOL comes with each of
// them; pinned there is about the KOL. The rest is as in a saved folder (Drive.vue). Of one that is down the server gives
// neither the cover nor the number.
export type Kol = { id: string; name: string; avatar_url: string | null; bio: string; fans: number; pinned: boolean }
export type Bought = {
  folder_id: string; name: string; media: 'video' | 'picture'; cover_url: string | null; count: number; pinned: boolean; has_update: boolean
  seen_at: string; down: boolean; kol: Kol
}
// One list for three pages: whether 网盘 has two parts, the KOLs there, and the folders of one of them.
export const bought = ref<Bought[] | null>(null)
export const boughtError = ref('')
export const loadBought = loader('/purchases', bought, boughtError)

// The pinned ones are on top; the sort holds for them as for the others.
export const pinnedFirst = <T>(list: T[], pinned: (item: T) => boolean) => [...list.filter(pinned), ...list.filter(i => !pinned(i))]
