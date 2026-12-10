import { graphql } from "@nhabe/api-client";

// Every query the storefront may run. `pnpm generate` in packages/api-client registers them with
// the gateway, which refuses any other document outside dev: change one, regenerate, and deploy
// the gateway before the storefront. A document holds exactly one operation.

// What a product card shows, shared by every list.
export const ProductCardFragment = graphql(`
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
`);

export const HomeQuery = graphql(`
  query Home($locale: Locale!) {
    products(locale: $locale, first: 12) {
      nodes {
        ...ProductCard
      }
    }
    categories(locale: $locale) {
      id
      parentId
      name
      slug
    }
  }
`);

export const RatingSummaryQuery = graphql(`
  query RatingSummary {
    ratingSummary {
      average
      count
    }
  }
`);

export const CategoriesQuery = graphql(`
  query Categories($locale: Locale!) {
    categories(locale: $locale) {
      id
      parentId
      name
      slug
    }
  }
`);

export const CatalogQuery = graphql(`
  query Catalog(
    $locale: Locale!
    $first: Int!
    $after: String
    $categoryId: ID
    $filter: ProductFilter
  ) {
    products(
      locale: $locale
      first: $first
      after: $after
      categoryId: $categoryId
      filter: $filter
    ) {
      nodes {
        ...ProductCard
      }
      pageInfo {
        hasNextPage
        endCursor
      }
    }
  }
`);

export const ProductQuery = graphql(`
  query Product($slug: String!, $locale: Locale!) {
    product(slug: $slug, locale: $locale) {
      id
      name
      slug
      slugs {
        locale
        slug
      }
      description
      listingPrice
      brand {
        name
      }
      ageMinMonths
      ageMaxMonths
      isVietnamese
      isOrganic
      isBpaFree
      images
      category {
        id
        name
        slug
      }
      skus {
        id
        code
        variantLabel
        isActive
        price
      }
    }
  }
`);

export const SearchQuery = graphql(`
  query Search($locale: Locale!, $query: String!) {
    search(locale: $locale, query: $query) {
      nodes {
        ...ProductCard
      }
    }
  }
`);

// Articles (B8.1). A list leaves `blocks` empty, so it does not ask for them.
export const ArticleCardFragment = graphql(`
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
`);

export const ArticlesQuery = graphql(`
  query Articles($locale: Locale!, $first: Int!, $after: String) {
    articles(locale: $locale, first: $first, after: $after) {
      nodes {
        ...ArticleCard
      }
      pageInfo {
        hasNextPage
        endCursor
      }
    }
  }
`);

export const ArticleQuery = graphql(`
  query Article($slug: String!, $locale: Locale!) {
    article(slug: $slug, locale: $locale) {
      ...ArticleCard
      locale
      slugs {
        locale
        slug
      }
      blocks {
        type
        text
        items {
          title
          text
        }
      }
      author {
        name
        role
      }
    }
  }
`);

// The product slugs for the sitemap, a page at a time.
export const SitemapProductsQuery = graphql(`
  query SitemapProducts($locale: Locale!, $first: Int!, $after: String) {
    products(locale: $locale, first: $first, after: $after) {
      nodes {
        slug
      }
      pageInfo {
        hasNextPage
        endCursor
      }
    }
  }
`);

// Who the access cookie says is signed in: null when anonymous, UNAUTHENTICATED (reason
// TOKEN_EXPIRED) when the token has expired and the client must refresh. Answered at the gateway
// from the token alone. No UI uses it yet (B4.4 adds the sign-in screen).
export const ViewerQuery = graphql(`
  query Viewer {
    viewer {
      id
    }
  }
`);

// The account page's data (B4.5a; no UI yet). Selecting more than `id` makes the gateway call user.
export const ChildFragment = graphql(`
  fragment ChildFields on Child {
    id
    nickname
    birthMonth
    gender
  }
`);

export const AddressFragment = graphql(`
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
`);

export const ProfileQuery = graphql(`
  query Profile {
    viewer {
      id
      phone
      children {
        ...ChildFields
      }
      addresses {
        ...AddressFields
      }
      notificationPreferences {
        topic
        enabled
      }
      consents {
        purpose
        granted
        policyVersion
        updatedAt
      }
    }
  }
`);

export const ProvincesQuery = graphql(`
  query Provinces {
    provinces {
      code
      name
    }
  }
`);

export const WardsQuery = graphql(`
  query Wards($provinceCode: String!) {
    wards(provinceCode: $provinceCode) {
      code
      name
    }
  }
`);

// Mutations: from the browser (cookie) each must send the X-CSRF-Token header, the value of the
// __Host-csrf cookie, or the gateway answers 403 FORBIDDEN (reason CSRF): refresh once and retry.
// A refusal the shopper can act on (NOT_FOUND for a child/address gone meanwhile, LIMIT_REACHED, CONSENT_REQUIRED,
// POLICY_OUTDATED, ROLE_HELD, INVALID_OTP, OTP_EXPIRED) is data in `userErrors`: pass the payload through `refused()`.
// BAD_USER_INPUT and RATE_LIMITED stay GatewayError codes.
export const AddChildMutation = graphql(`
  mutation AddChild($input: ChildInput!) {
    addChild(input: $input) {
      child {
        ...ChildFields
      }
      userErrors {
        code
      }
    }
  }
`);

export const UpdateChildMutation = graphql(`
  mutation UpdateChild($id: ID!, $input: ChildInput!) {
    updateChild(id: $id, input: $input) {
      child {
        ...ChildFields
      }
      userErrors {
        code
      }
    }
  }
`);

export const RemoveChildMutation = graphql(`
  mutation RemoveChild($id: ID!) {
    removeChild(id: $id) {
      removedChildId
      userErrors {
        code
      }
    }
  }
`);

export const AddAddressMutation = graphql(`
  mutation AddAddress($input: AddressInput!) {
    addAddress(input: $input) {
      address {
        ...AddressFields
      }
      userErrors {
        code
      }
    }
  }
`);

export const UpdateAddressMutation = graphql(`
  mutation UpdateAddress($id: ID!, $input: AddressInput!) {
    updateAddress(id: $id, input: $input) {
      address {
        ...AddressFields
      }
      userErrors {
        code
      }
    }
  }
`);

export const RemoveAddressMutation = graphql(`
  mutation RemoveAddress($id: ID!) {
    removeAddress(id: $id) {
      removedAddressId
      userErrors {
        code
      }
    }
  }
`);

export const SetDefaultAddressMutation = graphql(`
  mutation SetDefaultAddress($id: ID!) {
    setDefaultAddress(id: $id) {
      address {
        ...AddressFields
      }
      userErrors {
        code
      }
    }
  }
`);

export const UpdateNotificationPreferencesMutation = graphql(`
  mutation UpdateNotificationPreferences($preferences: [NotificationPreferenceInput!]!) {
    updateNotificationPreferences(preferences: $preferences) {
      preferences {
        topic
        enabled
      }
      userErrors {
        code
      }
    }
  }
`);

// Consent (B4.5b). \`policyVersion\` is the text the shopper was shown: the current one, or
// POLICY_OUTDATED. Withdrawing CHILD_DATA deletes the child profiles (\`childrenDeleted\`): confirm first.
export const SetConsentMutation = graphql(`
  mutation SetConsent($purpose: ConsentPurpose!, $granted: Boolean!, $policyVersion: String!) {
    setConsent(purpose: $purpose, granted: $granted, policyVersion: $policyVersion) {
      consent {
        purpose
        granted
        policyVersion
        updatedAt
      }
      childrenDeleted
      userErrors {
        code
      }
    }
  }
`);

// Deleting the account (B4.5c): two steps, one mutation each. The first sends a code to the
// shopper's own phone; the second deletes for good, so confirm with the shopper before it. userErrors:
// ROLE_HELD (revoke the role first), INVALID_OTP, OTP_EXPIRED; RATE_LIMITED is an error. After it succeeds, call
// POST /api/v1/auth/logout to clear the cookies.
export const RequestAccountDeletionOtpMutation = graphql(`
  mutation RequestAccountDeletionOtp {
    requestAccountDeletionOtp {
      requestId
      userErrors {
        code
      }
    }
  }
`);

export const DeleteAccountMutation = graphql(`
  mutation DeleteAccount($requestId: String!, $otp: String!) {
    deleteAccount(requestId: $requestId, otp: $otp) {
      ok
      userErrors {
        code
      }
    }
  }
`);

// Cart and checkout (the storefront's wiring is frontend 3.4/3.5; the load tests, infra/loadtest, run them already).
// Refusals are data in `userErrors`, not GraphQL errors. createOrder also needs the `Idempotency-Key` header.
// What the cart page shows of a line; the SKU is found in `product.skus` by `skuId`.
export const CartFieldsFragment = graphql(`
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
`);

export const CartQuery = graphql(`
  query Cart($locale: Locale!) {
    viewer {
      cart {
        ...CartFields
      }
    }
  }
`);

export const AddToCartMutation = graphql(`
  mutation AddToCart($skuId: ID!, $qty: Int!, $expectedUnitPrice: Int64!, $locale: Locale!) {
    addToCart(skuId: $skuId, qty: $qty, expectedUnitPrice: $expectedUnitPrice) {
      cart {
        ...CartFields
      }
      userErrors {
        code
        currentPrice
        availableQty
      }
    }
  }
`);

export const SetCartItemQtyMutation = graphql(`
  mutation SetCartItemQty($skuId: ID!, $qty: Int!, $expectedUnitPrice: Int64!, $locale: Locale!) {
    setCartItemQty(skuId: $skuId, qty: $qty, expectedUnitPrice: $expectedUnitPrice) {
      cart {
        ...CartFields
      }
      userErrors {
        code
        currentPrice
        availableQty
      }
    }
  }
`);

export const RemoveCartItemMutation = graphql(`
  mutation RemoveCartItem($skuId: ID!, $locale: Locale!) {
    removeCartItem(skuId: $skuId) {
      cart {
        ...CartFields
      }
      userErrors {
        code
        currentPrice
        availableQty
      }
    }
  }
`);

// Once per guest cart after sign-in; the browser clears its guest cart only when this answers.
export const MergeCartMutation = graphql(`
  mutation MergeCart($guestCartId: ID!, $lines: [GuestCartLineInput!]!, $locale: Locale!) {
    mergeCart(guestCartId: $guestCartId, lines: $lines) {
      cart {
        ...CartFields
      }
      alreadyMerged
      notes {
        skuId
        outcome
      }
    }
  }
`);

export const WishlistQuery = graphql(`
  query Wishlist($locale: Locale!) {
    viewer {
      wishlist(locale: $locale) {
        ...ProductCard
      }
    }
  }
`);

export const AddToWishlistMutation = graphql(`
  mutation AddToWishlist($productId: ID!) {
    addToWishlist(productId: $productId) {
      inWishlist
      userErrors {
        code
      }
    }
  }
`);

export const RemoveFromWishlistMutation = graphql(`
  mutation RemoveFromWishlist($productId: ID!) {
    removeFromWishlist(productId: $productId) {
      inWishlist
    }
  }
`);

export const CreateOrderMutation = graphql(`
  mutation CreateOrder($input: CreateOrderInput!) {
    createOrder(input: $input) {
      order {
        id
        orderNumber
        status
      }
      paymentRedirectUrl
      userErrors {
        code
        skuId
        currentPrice
      }
    }
  }
`);

// The shopper's orders and points (B6.8): every read is filtered by the token's user.
export const MyOrdersQuery = graphql(`
  query MyOrders($first: Int!, $after: String) {
    viewer {
      loyalty {
        points
      }
      orders(first: $first, after: $after) {
        nodes {
          id
          orderNumber
          status
          total
          placedAt
          lines {
            productName
            qty
          }
        }
        pageInfo {
          hasNextPage
          endCursor
        }
      }
    }
  }
`);
