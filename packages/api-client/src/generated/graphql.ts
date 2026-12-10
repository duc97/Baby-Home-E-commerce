/* eslint-disable */
/** Internal type. DO NOT USE DIRECTLY. */
type Exact<T extends { [key: string]: unknown }> = { [K in keyof T]: T[K] };
/** Internal type. DO NOT USE DIRECTLY. */
export type Incremental<T> = T | { [P in keyof T]?: P extends ' $fragmentName' | '__typename' ? T[P] : never };
import type { DocumentTypeDecoration } from '@graphql-typed-document-node/core';
export type AccountUserErrorCode =
  /** Child profiles need the CHILD_DATA consent: ask for it first. */
  | 'CONSENT_REQUIRED'
  /** The code is wrong. */
  | 'INVALID_OTP'
  /** 10 children or 20 addresses already. */
  | 'LIMIT_REACHED'
  /** The id names no child or address of the shopper's: the list on screen is stale (deleted in another tab). Reload it. */
  | 'NOT_FOUND'
  /** The code or its request has expired: ask for a new one. */
  | 'OTP_EXPIRED'
  /** The policy version sent is not the current one: show the current policy and ask again. */
  | 'POLICY_OUTDATED'
  /** The account holds a staff role: it must be revoked before the account can be deleted. */
  | 'ROLE_HELD';

/** Every field is replaced. `label` 1-40, `recipientName` 1-100, `streetLine` 1-200 characters; `phone` a Vietnamese mobile number (0xxxxxxxxx, 84xxxxxxxxx or +84xxxxxxxxx); `wardCode` must be a ward in force of `provinceCode`. */
export type AddressInput = {
  label: string;
  phone: string;
  provinceCode: string;
  recipientName: string;
  streetLine: string;
  wardCode: string;
};

export type ArticleBlockType =
  | 'HEADING'
  | 'LIST'
  | 'QUOTE'
  | 'TEXT';

/** Who a product is for. */
export type Audience =
  | 'BABY'
  | 'MOTHER'
  | 'PREGNANCY';

/** Why a cart change was refused. Nothing was changed. */
export type CartUserErrorCode =
  /** The cart already has 50 lines. */
  | 'LIMIT_REACHED'
  /** The wanted quantity is above `availableQty`. */
  | 'OUT_OF_STOCK'
  /** The price is not the one the shopper saw: `currentPrice` is. Show it and ask again with `expectedUnitPrice` set to it. */
  | 'PRICE_CHANGED'
  /** The SKU or its product is not for sale. */
  | 'SKU_UNAVAILABLE';

/** Every field is replaced. `birthMonth` is YYYY-MM, not in the future and at most 18 years back; `nickname` 1-40 characters. */
export type ChildInput = {
  birthMonth: string;
  gender?: Gender | null | undefined;
  nickname: string;
};

/** What a consent is for. The terms of use are accepted when signing in (the `termsVersion` of the verify call) and cannot be set here. */
export type ConsentPurpose =
  /** Keeping the child profiles. Withdrawing it deletes them. */
  | 'CHILD_DATA'
  /** Sending promotions. */
  | 'MARKETING'
  /** Using what the shopper looks at and buys to suggest products. */
  | 'PERSONALIZATION';

export type CreateOrderInput = {
  /** One of the shopper's saved addresses. */
  addressId: string | number;
  /** At most 500 characters. */
  customerNote?: string | null | undefined;
  /** 1-100 lines, each SKU once. */
  lines: Array<OrderLineInput>;
  /** The language of the notifications about this order, and of the names kept on it. */
  locale: Locale;
  paymentMethod: PaymentMethod;
  /** Loyalty points to spend, 0 to 10000000; each takes 10 VND off the lines that may take it. */
  points?: number | null | undefined;
  /** A voucher code: upper case, 4-32 of A-Z, 0-9 and -. One per order. It takes nothing off infant formula, and a cart with infant formula gets no gift. */
  voucherCode?: string | null | undefined;
};

export type Gender =
  | 'FEMALE'
  | 'MALE';

/** A line of the cart a shopper built while signed out (kept in the browser). */
export type GuestCartLineInput = {
  /** 1-99. */
  qty: number;
  skuId: string | number;
  /** The price the browser had shown for this line, in VND; above 0. */
  unitPriceSeen: number;
};

/** Content language. A product or category without a translation in the requested locale comes back in EN. */
export type Locale =
  | 'EN'
  | 'VI';

/** What became of a guest line that did not merge as it was. */
export type MergeOutcome =
  /** Merged with fewer than asked: stock allows no more. */
  | 'CAPPED'
  /** Dropped: the cart already has 50 lines. */
  | 'LIMIT_REACHED'
  /** Dropped: nothing in stock and the cart had no such line. */
  | 'OUT_OF_STOCK'
  /** Merged, but not at the price the browser had seen: the line carries the price now. */
  | 'PRICE_CHANGED'
  /** Dropped: unknown or no longer for sale. */
  | 'UNAVAILABLE';

export type NotificationPreferenceInput = {
  enabled: boolean;
  topic: NotificationTopic;
};

export type NotificationTopic =
  | 'ORDER'
  | 'PROMO'
  | 'TIP';

/** A line of the order: what the shopper wants and the price they saw. */
export type OrderLineInput = {
  /** The price the shopper saw, in VND; above 0. When it is not the price now the answer is a PRICE_CHANGED user error and nothing is placed. */
  expectedUnitPrice: number;
  /** 1-99. */
  qty: number;
  skuId: string | number;
};

/** Why no order was placed. Nothing was held or written. */
export type OrderUserErrorCode =
  /** The address is not one of the shopper's. */
  | 'ADDRESS_NOT_FOUND'
  /** The same request is still being processed: send it again, with the same Idempotency-Key, in a moment, and the answer is the order. */
  | 'IDEMPOTENCY_IN_PROGRESS'
  /** The Idempotency-Key was used for another request: a bug of the client. Make a new key. */
  | 'IDEMPOTENCY_KEY_REUSED'
  /** Some line has too little stock. */
  | 'OUT_OF_STOCK'
  /** The shopper has fewer points that are still good than they asked to spend. */
  | 'POINTS_INSUFFICIENT'
  /** The lines that may take points (not infant formula, gifts or flash-sale lines; with the voucher at most half a line) are worth less than the points asked. */
  | 'POINTS_NOT_APPLICABLE'
  /** The price of `skuId` is now `currentPrice`. Show it and ask again with `expectedUnitPrice` set to it. */
  | 'PRICE_CHANGED'
  /** The shopper has bought all they may of the flash sale at `skuId`. Ask again with `expectedUnitPrice` set to `currentPrice` (the regular price). */
  | 'PURCHASE_LIMIT_EXCEEDED'
  /** `skuId` is unknown or not for sale. */
  | 'SKU_UNAVAILABLE'
  | 'VOUCHER_EXPIRED'
  /** Used up in total, or by this shopper. */
  | 'VOUCHER_LIMIT_REACHED'
  /** The lines that may be discounted are worth less than the voucher's minimum. */
  | 'VOUCHER_MIN_ORDER'
  /** The voucher would take nothing off this cart (only infant formula in it). */
  | 'VOUCHER_NOT_APPLICABLE'
  /** No such voucher, or a private one that was not given to the shopper. */
  | 'VOUCHER_NOT_FOUND';

export type PaymentMethod =
  /** Cash on delivery. */
  | 'COD'
  | 'MOMO'
  | 'VNPAY'
  | 'ZALOPAY'
  /** Only in an answer: the order costs nothing after its voucher, so nothing is paid and it is CONFIRMED at once. Not accepted as input. */
  | 'ZERO_TOTAL';

/** All fields are optional; the ones given all apply. */
export type ProductFilter = {
  /** Start of the age window in months; give it with `ageToMonths` (0 <= from < to <= 32767). Keeps baby products whose age range overlaps [from, to), those without an upper limit included; mother and pregnancy products never match. */
  ageFromMonths?: number | null | undefined;
  /** End (excluded) of the age window in months. */
  ageToMonths?: number | null | undefined;
  audience?: Audience | null | undefined;
  /** VND, inclusive. */
  maxPrice?: number | null | undefined;
  /** VND, inclusive. */
  minPrice?: number | null | undefined;
};

export type WishlistUserErrorCode =
  /** The wishlist already holds 200 products. */
  | 'LIMIT_REACHED';

export type ProductCardFragment = { id: string, name: string, slug: string, listingPrice: number, ageMinMonths: number, ageMaxMonths: number | null, isVietnamese: boolean, images: Array<string>, brand: { name: string }, skus: Array<{ id: string, isActive: boolean, price: number | null }> };

export type HomeQueryVariables = Exact<{
  locale: Locale;
}>;


export type HomeQuery = { products: { nodes: Array<{ id: string, name: string, slug: string, listingPrice: number, ageMinMonths: number, ageMaxMonths: number | null, isVietnamese: boolean, images: Array<string>, brand: { name: string }, skus: Array<{ id: string, isActive: boolean, price: number | null }> }> }, categories: Array<{ id: string, parentId: string | null, name: string, slug: string }> };

export type RatingSummaryQueryVariables = Exact<{ [key: string]: never; }>;


export type RatingSummaryQuery = { ratingSummary: { average: number, count: number } | null };

export type CategoriesQueryVariables = Exact<{
  locale: Locale;
}>;


export type CategoriesQuery = { categories: Array<{ id: string, parentId: string | null, name: string, slug: string }> };

export type CatalogQueryVariables = Exact<{
  locale: Locale;
  first: number;
  after?: string | null | undefined;
  categoryId?: string | number | null | undefined;
  filter?: ProductFilter | null | undefined;
}>;


export type CatalogQuery = { products: { nodes: Array<{ id: string, name: string, slug: string, listingPrice: number, ageMinMonths: number, ageMaxMonths: number | null, isVietnamese: boolean, images: Array<string>, brand: { name: string }, skus: Array<{ id: string, isActive: boolean, price: number | null }> }>, pageInfo: { hasNextPage: boolean, endCursor: string | null } } };

export type ProductQueryVariables = Exact<{
  slug: string;
  locale: Locale;
}>;


export type ProductQuery = { product: { id: string, name: string, slug: string, description: string, listingPrice: number, ageMinMonths: number, ageMaxMonths: number | null, isVietnamese: boolean, isOrganic: boolean, isBpaFree: boolean, images: Array<string>, slugs: Array<{ locale: Locale, slug: string }>, brand: { name: string }, category: { id: string, name: string, slug: string } | null, skus: Array<{ id: string, code: string, variantLabel: string, isActive: boolean, price: number | null }> } | null };

export type SearchQueryVariables = Exact<{
  locale: Locale;
  query: string;
}>;


export type SearchQuery = { search: { nodes: Array<{ id: string, name: string, slug: string, listingPrice: number, ageMinMonths: number, ageMaxMonths: number | null, isVietnamese: boolean, images: Array<string>, brand: { name: string }, skus: Array<{ id: string, isActive: boolean, price: number | null }> }> } };

export type ArticleCardFragment = { id: string, slug: string, title: string, excerpt: string, publishedAt: string, readMinutes: number, tag: { slug: string, name: string } | null };

export type ArticlesQueryVariables = Exact<{
  locale: Locale;
  first: number;
  after?: string | null | undefined;
}>;


export type ArticlesQuery = { articles: { nodes: Array<{ id: string, slug: string, title: string, excerpt: string, publishedAt: string, readMinutes: number, tag: { slug: string, name: string } | null }>, pageInfo: { hasNextPage: boolean, endCursor: string | null } } };

export type ArticleQueryVariables = Exact<{
  slug: string;
  locale: Locale;
}>;


export type ArticleQuery = { article: { locale: Locale, id: string, slug: string, title: string, excerpt: string, publishedAt: string, readMinutes: number, slugs: Array<{ locale: Locale, slug: string }>, blocks: Array<{ type: ArticleBlockType, text: string | null, items: Array<{ title: string, text: string }> | null }>, author: { name: string, role: string }, tag: { slug: string, name: string } | null } | null };

export type SitemapProductsQueryVariables = Exact<{
  locale: Locale;
  first: number;
  after?: string | null | undefined;
}>;


export type SitemapProductsQuery = { products: { nodes: Array<{ slug: string }>, pageInfo: { hasNextPage: boolean, endCursor: string | null } } };

export type ViewerQueryVariables = Exact<{ [key: string]: never; }>;


export type ViewerQuery = { viewer: { id: string } | null };

export type ChildFieldsFragment = { id: string, nickname: string, birthMonth: string, gender: Gender | null };

export type AddressFieldsFragment = { id: string, label: string, recipientName: string, phone: string, provinceCode: string, wardCode: string, streetLine: string, isDefault: boolean };

export type ProfileQueryVariables = Exact<{ [key: string]: never; }>;


export type ProfileQuery = { viewer: { id: string, phone: string, children: Array<{ id: string, nickname: string, birthMonth: string, gender: Gender | null }>, addresses: Array<{ id: string, label: string, recipientName: string, phone: string, provinceCode: string, wardCode: string, streetLine: string, isDefault: boolean }>, notificationPreferences: Array<{ topic: NotificationTopic, enabled: boolean }>, consents: Array<{ purpose: ConsentPurpose, granted: boolean, policyVersion: string | null, updatedAt: string | null }> } | null };

export type ProvincesQueryVariables = Exact<{ [key: string]: never; }>;


export type ProvincesQuery = { provinces: Array<{ code: string, name: string }> };

export type WardsQueryVariables = Exact<{
  provinceCode: string;
}>;


export type WardsQuery = { wards: Array<{ code: string, name: string }> };

export type AddChildMutationVariables = Exact<{
  input: ChildInput;
}>;


export type AddChildMutation = { addChild: { child: { id: string, nickname: string, birthMonth: string, gender: Gender | null } | null, userErrors: Array<{ code: AccountUserErrorCode }> } };

export type UpdateChildMutationVariables = Exact<{
  id: string | number;
  input: ChildInput;
}>;


export type UpdateChildMutation = { updateChild: { child: { id: string, nickname: string, birthMonth: string, gender: Gender | null } | null, userErrors: Array<{ code: AccountUserErrorCode }> } };

export type RemoveChildMutationVariables = Exact<{
  id: string | number;
}>;


export type RemoveChildMutation = { removeChild: { removedChildId: string | null, userErrors: Array<{ code: AccountUserErrorCode }> } };

export type AddAddressMutationVariables = Exact<{
  input: AddressInput;
}>;


export type AddAddressMutation = { addAddress: { address: { id: string, label: string, recipientName: string, phone: string, provinceCode: string, wardCode: string, streetLine: string, isDefault: boolean } | null, userErrors: Array<{ code: AccountUserErrorCode }> } };

export type UpdateAddressMutationVariables = Exact<{
  id: string | number;
  input: AddressInput;
}>;


export type UpdateAddressMutation = { updateAddress: { address: { id: string, label: string, recipientName: string, phone: string, provinceCode: string, wardCode: string, streetLine: string, isDefault: boolean } | null, userErrors: Array<{ code: AccountUserErrorCode }> } };

export type RemoveAddressMutationVariables = Exact<{
  id: string | number;
}>;


export type RemoveAddressMutation = { removeAddress: { removedAddressId: string | null, userErrors: Array<{ code: AccountUserErrorCode }> } };

export type SetDefaultAddressMutationVariables = Exact<{
  id: string | number;
}>;


export type SetDefaultAddressMutation = { setDefaultAddress: { address: { id: string, label: string, recipientName: string, phone: string, provinceCode: string, wardCode: string, streetLine: string, isDefault: boolean } | null, userErrors: Array<{ code: AccountUserErrorCode }> } };

export type UpdateNotificationPreferencesMutationVariables = Exact<{
  preferences: Array<NotificationPreferenceInput> | NotificationPreferenceInput;
}>;


export type UpdateNotificationPreferencesMutation = { updateNotificationPreferences: { preferences: Array<{ topic: NotificationTopic, enabled: boolean }>, userErrors: Array<{ code: AccountUserErrorCode }> } };

export type SetConsentMutationVariables = Exact<{
  purpose: ConsentPurpose;
  granted: boolean;
  policyVersion: string;
}>;


export type SetConsentMutation = { setConsent: { childrenDeleted: number, consent: { purpose: ConsentPurpose, granted: boolean, policyVersion: string | null, updatedAt: string | null } | null, userErrors: Array<{ code: AccountUserErrorCode }> } };

export type RequestAccountDeletionOtpMutationVariables = Exact<{ [key: string]: never; }>;


export type RequestAccountDeletionOtpMutation = { requestAccountDeletionOtp: { requestId: string | null, userErrors: Array<{ code: AccountUserErrorCode }> } };

export type DeleteAccountMutationVariables = Exact<{
  requestId: string;
  otp: string;
}>;


export type DeleteAccountMutation = { deleteAccount: { ok: boolean, userErrors: Array<{ code: AccountUserErrorCode }> } };

export type CartFieldsFragment = { lines: Array<{ skuId: string, qty: number, unitPriceSeen: number, unitPrice: number | null, availableQty: number, buyable: boolean, product: { name: string, slug: string, ageMinMonths: number, ageMaxMonths: number | null, brand: { name: string }, skus: Array<{ id: string, variantLabel: string }> } | null }> };

export type CartQueryVariables = Exact<{
  locale: Locale;
}>;


export type CartQuery = { viewer: { cart: { lines: Array<{ skuId: string, qty: number, unitPriceSeen: number, unitPrice: number | null, availableQty: number, buyable: boolean, product: { name: string, slug: string, ageMinMonths: number, ageMaxMonths: number | null, brand: { name: string }, skus: Array<{ id: string, variantLabel: string }> } | null }> } } | null };

export type AddToCartMutationVariables = Exact<{
  skuId: string | number;
  qty: number;
  expectedUnitPrice: number;
  locale: Locale;
}>;


export type AddToCartMutation = { addToCart: { cart: { lines: Array<{ skuId: string, qty: number, unitPriceSeen: number, unitPrice: number | null, availableQty: number, buyable: boolean, product: { name: string, slug: string, ageMinMonths: number, ageMaxMonths: number | null, brand: { name: string }, skus: Array<{ id: string, variantLabel: string }> } | null }> }, userErrors: Array<{ code: CartUserErrorCode, currentPrice: number | null, availableQty: number | null }> } };

export type SetCartItemQtyMutationVariables = Exact<{
  skuId: string | number;
  qty: number;
  expectedUnitPrice: number;
  locale: Locale;
}>;


export type SetCartItemQtyMutation = { setCartItemQty: { cart: { lines: Array<{ skuId: string, qty: number, unitPriceSeen: number, unitPrice: number | null, availableQty: number, buyable: boolean, product: { name: string, slug: string, ageMinMonths: number, ageMaxMonths: number | null, brand: { name: string }, skus: Array<{ id: string, variantLabel: string }> } | null }> }, userErrors: Array<{ code: CartUserErrorCode, currentPrice: number | null, availableQty: number | null }> } };

export type RemoveCartItemMutationVariables = Exact<{
  skuId: string | number;
  locale: Locale;
}>;


export type RemoveCartItemMutation = { removeCartItem: { cart: { lines: Array<{ skuId: string, qty: number, unitPriceSeen: number, unitPrice: number | null, availableQty: number, buyable: boolean, product: { name: string, slug: string, ageMinMonths: number, ageMaxMonths: number | null, brand: { name: string }, skus: Array<{ id: string, variantLabel: string }> } | null }> }, userErrors: Array<{ code: CartUserErrorCode, currentPrice: number | null, availableQty: number | null }> } };

export type MergeCartMutationVariables = Exact<{
  guestCartId: string | number;
  lines: Array<GuestCartLineInput> | GuestCartLineInput;
  locale: Locale;
}>;


export type MergeCartMutation = { mergeCart: { alreadyMerged: boolean, cart: { lines: Array<{ skuId: string, qty: number, unitPriceSeen: number, unitPrice: number | null, availableQty: number, buyable: boolean, product: { name: string, slug: string, ageMinMonths: number, ageMaxMonths: number | null, brand: { name: string }, skus: Array<{ id: string, variantLabel: string }> } | null }> }, notes: Array<{ skuId: string, outcome: MergeOutcome }> } };

export type WishlistQueryVariables = Exact<{
  locale: Locale;
}>;


export type WishlistQuery = { viewer: { wishlist: Array<{ id: string, name: string, slug: string, listingPrice: number, ageMinMonths: number, ageMaxMonths: number | null, isVietnamese: boolean, images: Array<string>, brand: { name: string }, skus: Array<{ id: string, isActive: boolean, price: number | null }> }> } | null };

export type AddToWishlistMutationVariables = Exact<{
  productId: string | number;
}>;


export type AddToWishlistMutation = { addToWishlist: { inWishlist: boolean, userErrors: Array<{ code: WishlistUserErrorCode }> } };

export type RemoveFromWishlistMutationVariables = Exact<{
  productId: string | number;
}>;


export type RemoveFromWishlistMutation = { removeFromWishlist: { inWishlist: boolean } };

export type CreateOrderMutationVariables = Exact<{
  input: CreateOrderInput;
}>;


export type CreateOrderMutation = { createOrder: { paymentRedirectUrl: string | null, order: { id: string, orderNumber: string, status: string } | null, userErrors: Array<{ code: OrderUserErrorCode, skuId: string | null, currentPrice: number | null }> } };

export type MyOrdersQueryVariables = Exact<{
  first: number;
  after?: string | null | undefined;
}>;


export type MyOrdersQuery = { viewer: { loyalty: { points: number }, orders: { nodes: Array<{ id: string, orderNumber: string, status: string, total: number, placedAt: string | null, lines: Array<{ productName: string, qty: number }> }>, pageInfo: { hasNextPage: boolean, endCursor: string | null } } } | null };

export class TypedDocumentString<TResult, TVariables>
  extends String
  implements DocumentTypeDecoration<TResult, TVariables>
{
  __apiType?: NonNullable<DocumentTypeDecoration<TResult, TVariables>['__apiType']>;
  private value: string;
  public __meta__?: Record<string, any> | undefined;

  constructor(value: string, __meta__?: Record<string, any> | undefined) {
    super(value);
    this.value = value;
    this.__meta__ = __meta__;
  }

  override toString(): string & DocumentTypeDecoration<TResult, TVariables> {
    return this.value;
  }
}
export const ProductCardFragmentDoc = new TypedDocumentString(`
    fragment ProductCard on Product {
  id
  name
  slug
  listingPrice
  brand {
    name
  }
  ageMinMonths
  ageMaxMonths
  isVietnamese
  images
  skus {
    id
    isActive
    price
  }
}
    `, {"fragmentName":"ProductCard"}) as unknown as TypedDocumentString<ProductCardFragment, unknown>;
export const ArticleCardFragmentDoc = new TypedDocumentString(`
    fragment ArticleCard on Article {
  id
  slug
  title
  excerpt
  tag {
    slug
    name
  }
  publishedAt
  readMinutes
}
    `, {"fragmentName":"ArticleCard"}) as unknown as TypedDocumentString<ArticleCardFragment, unknown>;
export const ChildFieldsFragmentDoc = new TypedDocumentString(`
    fragment ChildFields on Child {
  id
  nickname
  birthMonth
  gender
}
    `, {"fragmentName":"ChildFields"}) as unknown as TypedDocumentString<ChildFieldsFragment, unknown>;
export const AddressFieldsFragmentDoc = new TypedDocumentString(`
    fragment AddressFields on Address {
  id
  label
  recipientName
  phone
  provinceCode
  wardCode
  streetLine
  isDefault
}
    `, {"fragmentName":"AddressFields"}) as unknown as TypedDocumentString<AddressFieldsFragment, unknown>;
export const CartFieldsFragmentDoc = new TypedDocumentString(`
    fragment CartFields on Cart {
  lines {
    skuId
    qty
    unitPriceSeen
    unitPrice
    availableQty
    buyable
    product(locale: $locale) {
      name
      slug
      brand {
        name
      }
      ageMinMonths
      ageMaxMonths
      skus {
        id
        variantLabel
      }
    }
  }
}
    `, {"fragmentName":"CartFields"}) as unknown as TypedDocumentString<CartFieldsFragment, unknown>;
export const HomeDocument = {"__meta__":{"hash":"8e59c3f7cf935c28b6ee0ad710e180aab5136300e6af0c1f06b85e38e866ba0e"}} as unknown as TypedDocumentString<HomeQuery, HomeQueryVariables>;
export const RatingSummaryDocument = {"__meta__":{"hash":"55af58d30c8d008d14205a511c2531004def35588b8ddcd5a1a3d9fd55353c8a"}} as unknown as TypedDocumentString<RatingSummaryQuery, RatingSummaryQueryVariables>;
export const CategoriesDocument = {"__meta__":{"hash":"6681968ab758e17baa9fa598f6e0d76bb7baf11a538af83cdf8020925be0965c"}} as unknown as TypedDocumentString<CategoriesQuery, CategoriesQueryVariables>;
export const CatalogDocument = {"__meta__":{"hash":"7201fc5695f3e5a10675b51766cb22a32ed901af8dd26ae26aa16c79a83392de"}} as unknown as TypedDocumentString<CatalogQuery, CatalogQueryVariables>;
export const ProductDocument = {"__meta__":{"hash":"7fbfb33bae727337b212381871ff10ecd4c1814e84b4482d66829dadbe5c5453"}} as unknown as TypedDocumentString<ProductQuery, ProductQueryVariables>;
export const SearchDocument = {"__meta__":{"hash":"52b7ae8621d9573fd13129cc4386a65c0f903d02b465533e31056427214e5836"}} as unknown as TypedDocumentString<SearchQuery, SearchQueryVariables>;
export const ArticlesDocument = {"__meta__":{"hash":"65e89d5d104696f667580c14c454e56db61f83c9680bee72d0eca3c9ebb3dc11"}} as unknown as TypedDocumentString<ArticlesQuery, ArticlesQueryVariables>;
export const ArticleDocument = {"__meta__":{"hash":"4e571889bd8684305af249f20c8f57a7fc26302b5bdbc53e5ee0e8b9514cbf57"}} as unknown as TypedDocumentString<ArticleQuery, ArticleQueryVariables>;
export const SitemapProductsDocument = {"__meta__":{"hash":"df22f4db1e2fc9bb72ad6aae942d5db80dc92c2222e8123af597bcb364c17b8b"}} as unknown as TypedDocumentString<SitemapProductsQuery, SitemapProductsQueryVariables>;
export const ViewerDocument = {"__meta__":{"hash":"71f0d9e34d8d732a1bdf17fff2b14c4bc01436b1c14a508b43d464405098b57c"}} as unknown as TypedDocumentString<ViewerQuery, ViewerQueryVariables>;
export const ProfileDocument = {"__meta__":{"hash":"a1fe9c5fde093000fc682962e0af99843ae6648ab5752fe37798c13eda057530"}} as unknown as TypedDocumentString<ProfileQuery, ProfileQueryVariables>;
export const ProvincesDocument = {"__meta__":{"hash":"fb69c3fb2786cfd01edef74f4c258dabd7627bcc1f66dac1f155bcb02128195d"}} as unknown as TypedDocumentString<ProvincesQuery, ProvincesQueryVariables>;
export const WardsDocument = {"__meta__":{"hash":"2b8b7880155527ecb20dfe1024bfcf39e3a6deb2ceaaa09eb2c81b9135e0f87a"}} as unknown as TypedDocumentString<WardsQuery, WardsQueryVariables>;
export const AddChildDocument = {"__meta__":{"hash":"38132cead522e12deabd94d38a1c11734ef2dcf0eb36dd2824bea686fe4cd2d9"}} as unknown as TypedDocumentString<AddChildMutation, AddChildMutationVariables>;
export const UpdateChildDocument = {"__meta__":{"hash":"641e3ecd61f651708bc40acecdbae3908fa3bfa874806292b88a68cf62eadd0e"}} as unknown as TypedDocumentString<UpdateChildMutation, UpdateChildMutationVariables>;
export const RemoveChildDocument = {"__meta__":{"hash":"76ee927215976aefcd3ccf1eb452a88fe2b686426e24a8b3b269a6ed72b7b750"}} as unknown as TypedDocumentString<RemoveChildMutation, RemoveChildMutationVariables>;
export const AddAddressDocument = {"__meta__":{"hash":"281916da98660599c3c0a5aed5e0c1fd6c25ff56c623975c90e099ad17d0a632"}} as unknown as TypedDocumentString<AddAddressMutation, AddAddressMutationVariables>;
export const UpdateAddressDocument = {"__meta__":{"hash":"ec53424bc7d3caf3d3574bdd08dbe1f61ca75c7e66cb86e6227b92ea69654788"}} as unknown as TypedDocumentString<UpdateAddressMutation, UpdateAddressMutationVariables>;
export const RemoveAddressDocument = {"__meta__":{"hash":"9240ddd30486cdb86460464246aebbb04878b3f52756d5340d53aed174bf4790"}} as unknown as TypedDocumentString<RemoveAddressMutation, RemoveAddressMutationVariables>;
export const SetDefaultAddressDocument = {"__meta__":{"hash":"130392c4005065e0a6747b56b63c5abbd93fec17a1291355756929f1e0f61863"}} as unknown as TypedDocumentString<SetDefaultAddressMutation, SetDefaultAddressMutationVariables>;
export const UpdateNotificationPreferencesDocument = {"__meta__":{"hash":"d8fb5d1bc8f8cae576169082fb7f656b93c4ee77e875b0abd800c0180daec266"}} as unknown as TypedDocumentString<UpdateNotificationPreferencesMutation, UpdateNotificationPreferencesMutationVariables>;
export const SetConsentDocument = {"__meta__":{"hash":"06b1b613abd61a32556528f5ce5996c5e45b70a84f4da54f44a98903706722ea"}} as unknown as TypedDocumentString<SetConsentMutation, SetConsentMutationVariables>;
export const RequestAccountDeletionOtpDocument = {"__meta__":{"hash":"d05a90f83f4d02ec7fa8827c3e733a33a2713a0a3f196a56ea0c23d98fb8affa"}} as unknown as TypedDocumentString<RequestAccountDeletionOtpMutation, RequestAccountDeletionOtpMutationVariables>;
export const DeleteAccountDocument = {"__meta__":{"hash":"98be04777d532c364a7b3a977ad122f2da45fb2a38a40c64075c21d83fee6ee6"}} as unknown as TypedDocumentString<DeleteAccountMutation, DeleteAccountMutationVariables>;
export const CartDocument = {"__meta__":{"hash":"8bcd76986a299d4eb7b996bb2cf7ae80a818a61f78aa1988e8ec3c1f88a0f73f"}} as unknown as TypedDocumentString<CartQuery, CartQueryVariables>;
export const AddToCartDocument = {"__meta__":{"hash":"2e2ebab4f5140aa26ed1ad53577e69079bf8788bbfa98adf4afa36a92dc6d038"}} as unknown as TypedDocumentString<AddToCartMutation, AddToCartMutationVariables>;
export const SetCartItemQtyDocument = {"__meta__":{"hash":"a20e7b16fbe59462951790a5cedcb42596473e2340c7c0d2450189195d00eca4"}} as unknown as TypedDocumentString<SetCartItemQtyMutation, SetCartItemQtyMutationVariables>;
export const RemoveCartItemDocument = {"__meta__":{"hash":"41766741a4a349e96474253b0f8da72a06c0d8f9d560accf1026c4cb1c5e37ad"}} as unknown as TypedDocumentString<RemoveCartItemMutation, RemoveCartItemMutationVariables>;
export const MergeCartDocument = {"__meta__":{"hash":"e6fd779deac549ee81597b7565834d2c67a51ab26c5422d309a6decca698c78f"}} as unknown as TypedDocumentString<MergeCartMutation, MergeCartMutationVariables>;
export const WishlistDocument = {"__meta__":{"hash":"d3e9191466026c648c3972a1283a96b1a5d2ae197906910cb6217d6367c0746d"}} as unknown as TypedDocumentString<WishlistQuery, WishlistQueryVariables>;
export const AddToWishlistDocument = {"__meta__":{"hash":"59fb57689fa184482771b154e795a5c09029446bd7442b4efc2b7d5824c99b2c"}} as unknown as TypedDocumentString<AddToWishlistMutation, AddToWishlistMutationVariables>;
export const RemoveFromWishlistDocument = {"__meta__":{"hash":"798dcaaa86915c0e853143b9d93ee5d1433014af7f1663a6f9e664a99d4d73f6"}} as unknown as TypedDocumentString<RemoveFromWishlistMutation, RemoveFromWishlistMutationVariables>;
export const CreateOrderDocument = {"__meta__":{"hash":"f0d0caf518fd6817e592595259fb3242d93f583eb32220ca359825107dfefc6e"}} as unknown as TypedDocumentString<CreateOrderMutation, CreateOrderMutationVariables>;
export const MyOrdersDocument = {"__meta__":{"hash":"639b107af03f14019681595c75b6ebbe0e5b7d7fb0cdd1a923de8baaeb6329c5"}} as unknown as TypedDocumentString<MyOrdersQuery, MyOrdersQueryVariables>;