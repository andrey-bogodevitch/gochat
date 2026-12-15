export type Role = 'admin' | 'user'

export interface User {
  id: number
  login: string
  display_name: string
  role: Role
  active: boolean
  created_at: string
}

export interface Invite {
  id: number
  created_by: number
  created_at: string
  expires_at: string
  used_by?: number
  used_at?: string
  revoked_at?: string
  state: 'active' | 'used' | 'revoked' | 'expired'
}

export interface Member {
  id: number
  login: string
  display_name: string
  role: Role
  active: boolean
}

export type ConversationType = 'general' | 'direct'

export interface ReadMarker {
  conversation_id: number
  user_id: number
  last_read_message_id: number
  read_at?: string
}

export interface Attachment {
  id: number
  message_id?: number
  owner_id?: number
  name: string
  mime: string
  size: number
  sha256?: string
  inline: boolean
  created_at: string
}

export interface Reaction {
  emoji: string
  user_id: number
  created_at: string
}

export interface ReplyPreview {
  id: number
  author_id: number
  author_name: string
  body: string
  deleted: boolean
}

export interface Message {
  id: number
  conversation_id: number
  author_id: number
  author_name: string
  body: string
  reply_to?: ReplyPreview
  created_at: string
  edited_at?: string
  deleted_at?: string
  attachments: Attachment[]
  reactions: Reaction[]
}

export interface MessagePage {
  messages: Message[]
  next_before?: number
}

export interface Conversation {
  id: number
  type: ConversationType
  created_at: string
  members: Member[]
  read_markers: ReadMarker[]
  last_message?: Message
  unread_count: number
}
