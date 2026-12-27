// The login of a KOL or a reviewer. state 1: has not logged in since it was made or reset; 2 in use; 3 stopped.
export type Account = { id: string; account: string; name: string; state: 1 | 2 | 3; last_login_at: string | null }
export const accountState = { 1: '等待首次登录', 2: '正常', 3: '已停用' }

export type Kol = Account & {
  avatar_url: string | null; bio: string
  fans_base: number // made up, for a KOL who starts from nothing
  follows: number // real ones. Users see the sum.
  posts: number
  posts_hidden: boolean // stopped together with the account
}

// One of the values of the domain page. spare: what the server's configuration allows, because more than this setting has to
// know the address. null: any will do. adopted: the server works with it, which takes it up to 10 seconds.
export type Setting = { key: string; now: string; spare: string[] | null; adopted: boolean }

// Shown once: the server keeps only a hash of the password.
export type Login = { url: string; account: string; password: string }
