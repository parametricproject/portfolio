import type {AttributeType, NativeSource} from './focus-contract'

export interface QualifiedSourceQuery {
  kind: 'entity'
  text?: string
  qualifiedId?: string
  domainId?: string
  attributeName?: string
  valueType?: AttributeType
  value?: string
  offset: number
  limit: number
}

export interface QualifiedSource extends NativeSource {
  key?: string
  qualifiedId?: string
  aliases?: readonly string[]
}

export interface QualifiedSourceResults {
  items: QualifiedSource[]
  more: boolean
  ambiguous: boolean
}
