// Compile-time contract between the hand-written views of the staff API (lib/catalog.ts, promotion.ts, content.ts)
// and the gateway's wire format: protojson of the admin protos, typed in lib/gen by `pnpm generate`. A field renamed,
// removed or retyped in a .proto makes `tsc` fail here instead of a page reading `undefined` at runtime.
// The views stay hand-written because the generated *Json types make every field optional, while the gateway
// marshals with EmitUnpopulated (every field present, an unset message as null).
import type {
  AdminOptionJson,
  AdminBrandJson,
  AdminCategoryJson,
  AdminProductRowJson,
  AdminSkuRowJson,
  AdminProductJson,
  AdminScheduleJson,
  AdminSkuJson,
  SkuStockJson,
  AddOptionValueRequestJson,
  AddSkuRequestJson,
  CreateBundleRequestJson,
  CreatePriceScheduleRequestJson,
  EndPriceScheduleRequestJson,
  SetProductStatusRequestJson,
  SetSkuPriceRequestJson,
  UpdateProductRequestJson,
  UpdateSkuRequestJson,
} from "./gen/catalog/v1/admin_pb";
import type {
  AdminArticleJson,
  AdminAuthorJson,
  AdminTagJson,
  TranslationJson,
  SetArticleStatusRequestJson,
  UpdateArticleRequestJson,
} from "./gen/content/v1/admin_pb";
import type {
  EndVoucherRequestJson,
  FlashSaleJson,
  SetVoucherUsageLimitRequestJson,
  VoucherApprovalJson,
  VoucherJson,
} from "./gen/order/v1/admin_pb";
import type {
  Brand,
  Category,
  Option,
  Product,
  ProductRow,
  Schedule,
  Sku,
  SkuHit,
  SkuStock,
} from "./catalog";
import type { Article, Author, Tag, Translation as ArticleTranslation } from "./content";
import type { FlashSale, Voucher, VoucherApproval } from "./promotion";

/** null on the wire is an unset message field, which the generated types spell as an absent one. A map (an index
 * signature: proto map fields, google.protobuf.Struct) is left as it is: a JSON null inside a Struct is a value. */
type Denull<T> = T extends null
  ? undefined
  : T extends readonly (infer E)[]
    ? Denull<E>[]
    : T extends object
      ? string extends keyof T
        ? T
        : { [K in keyof T]: Denull<T[K]> }
      : T;

/** true when every field of the view T is a field of the wire type J, of a compatible type. */
type Matches<T, J> = [Exclude<keyof T, keyof J>] extends [never]
  ? Denull<T> extends J
    ? true
    : false
  : false;
type Expect<T extends true> = T;

export type WireContract = [
  Expect<Matches<Product, AdminProductJson>>,
  Expect<Matches<Option, AdminOptionJson>>,
  Expect<Matches<Sku, AdminSkuJson>>,
  Expect<Matches<Schedule, AdminScheduleJson>>,
  Expect<Matches<SkuStock, SkuStockJson>>,
  Expect<Matches<ProductRow, AdminProductRowJson>>,
  Expect<Matches<SkuHit, AdminSkuRowJson>>,
  Expect<Matches<Brand, AdminBrandJson>>,
  Expect<Matches<Category, AdminCategoryJson>>,
  Expect<Matches<Voucher, VoucherJson>>,
  Expect<Matches<VoucherApproval, VoucherApprovalJson>>,
  Expect<Matches<FlashSale, FlashSaleJson>>,
  Expect<Matches<Article, AdminArticleJson>>,
  Expect<Matches<ArticleTranslation, TranslationJson>>,
  Expect<Matches<Author, AdminAuthorJson>>,
  Expect<Matches<Tag, AdminTagJson>>,
];

/** What a write may send: the protojson of its request message, which the gateway decodes refusing an unknown field
 * (400). The helpers that post to several routes take the union of those routes' requests, so a key no request has
 * fails `tsc`. Path parameters (productId, skuId…) are set by the gateway from the URL. */
export type ProductWrite =
  | UpdateProductRequestJson
  | SetProductStatusRequestJson
  | AddOptionValueRequestJson
  | AddSkuRequestJson
  | UpdateSkuRequestJson
  | SetSkuPriceRequestJson
  | CreatePriceScheduleRequestJson
  | EndPriceScheduleRequestJson
  | CreateBundleRequestJson;
export type ArticleWrite = UpdateArticleRequestJson | SetArticleStatusRequestJson;
export type VoucherWrite = EndVoucherRequestJson | SetVoucherUsageLimitRequestJson;
