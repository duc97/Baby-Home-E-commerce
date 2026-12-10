/* eslint-disable */
import * as types from './graphql';



/**
 * Map of all GraphQL operations in the project.
 *
 * This map has several performance disadvantages:
 * 1. It is not tree-shakeable, so it will include all operations in the project.
 * 2. It is not minifiable, so the string of a GraphQL query will be multiple times inside the bundle.
 * 3. It does not support dead code elimination, so it will add unused operations.
 *
 * Therefore it is highly recommended to use the babel or swc plugin for production.
 * Learn more about it here: https://the-guild.dev/graphql/codegen/plugins/presets/preset-client#reducing-bundle-size
 */
type Documents = {
    "\n  fragment ProductCard on Product {\n    id\n    name\n    slug\n    listingPrice\n    brand {\n      name\n    }\n    ageMinMonths\n    ageMaxMonths\n    isVietnamese\n    images\n    skus {\n      id\n      isActive\n      price\n    }\n  }\n": typeof types.ProductCardFragmentDoc,
    "\n  query Home($locale: Locale!) {\n    products(locale: $locale, first: 12) {\n      nodes {\n        ...ProductCard\n      }\n    }\n    categories(locale: $locale) {\n      id\n      parentId\n      name\n      slug\n    }\n  }\n": typeof types.HomeDocument,
    "\n  query RatingSummary {\n    ratingSummary {\n      average\n      count\n    }\n  }\n": typeof types.RatingSummaryDocument,
    "\n  query Categories($locale: Locale!) {\n    categories(locale: $locale) {\n      id\n      parentId\n      name\n      slug\n    }\n  }\n": typeof types.CategoriesDocument,
    "\n  query Catalog(\n    $locale: Locale!\n    $first: Int!\n    $after: String\n    $categoryId: ID\n    $filter: ProductFilter\n  ) {\n    products(\n      locale: $locale\n      first: $first\n      after: $after\n      categoryId: $categoryId\n      filter: $filter\n    ) {\n      nodes {\n        ...ProductCard\n      }\n      pageInfo {\n        hasNextPage\n        endCursor\n      }\n    }\n  }\n": typeof types.CatalogDocument,
    "\n  query Product($slug: String!, $locale: Locale!) {\n    product(slug: $slug, locale: $locale) {\n      id\n      name\n      slug\n      slugs {\n        locale\n        slug\n      }\n      description\n      listingPrice\n      brand {\n        name\n      }\n      ageMinMonths\n      ageMaxMonths\n      isVietnamese\n      isOrganic\n      isBpaFree\n      images\n      category {\n        id\n        name\n        slug\n      }\n      skus {\n        id\n        code\n        variantLabel\n        isActive\n        price\n      }\n    }\n  }\n": typeof types.ProductDocument,
    "\n  query Search($locale: Locale!, $query: String!) {\n    search(locale: $locale, query: $query) {\n      nodes {\n        ...ProductCard\n      }\n    }\n  }\n": typeof types.SearchDocument,
    "\n  fragment ArticleCard on Article {\n    id\n    slug\n    title\n    excerpt\n    tag {\n      slug\n      name\n    }\n    publishedAt\n    readMinutes\n  }\n": typeof types.ArticleCardFragmentDoc,
    "\n  query Articles($locale: Locale!, $first: Int!, $after: String) {\n    articles(locale: $locale, first: $first, after: $after) {\n      nodes {\n        ...ArticleCard\n      }\n      pageInfo {\n        hasNextPage\n        endCursor\n      }\n    }\n  }\n": typeof types.ArticlesDocument,
    "\n  query Article($slug: String!, $locale: Locale!) {\n    article(slug: $slug, locale: $locale) {\n      ...ArticleCard\n      locale\n      slugs {\n        locale\n        slug\n      }\n      blocks {\n        type\n        text\n        items {\n          title\n          text\n        }\n      }\n      author {\n        name\n        role\n      }\n    }\n  }\n": typeof types.ArticleDocument,
    "\n  query SitemapProducts($locale: Locale!, $first: Int!, $after: String) {\n    products(locale: $locale, first: $first, after: $after) {\n      nodes {\n        slug\n      }\n      pageInfo {\n        hasNextPage\n        endCursor\n      }\n    }\n  }\n": typeof types.SitemapProductsDocument,
    "\n  query Viewer {\n    viewer {\n      id\n    }\n  }\n": typeof types.ViewerDocument,
    "\n  fragment ChildFields on Child {\n    id\n    nickname\n    birthMonth\n    gender\n  }\n": typeof types.ChildFieldsFragmentDoc,
    "\n  fragment AddressFields on Address {\n    id\n    label\n    recipientName\n    phone\n    provinceCode\n    wardCode\n    streetLine\n    isDefault\n  }\n": typeof types.AddressFieldsFragmentDoc,
    "\n  query Profile {\n    viewer {\n      id\n      phone\n      children {\n        ...ChildFields\n      }\n      addresses {\n        ...AddressFields\n      }\n      notificationPreferences {\n        topic\n        enabled\n      }\n      consents {\n        purpose\n        granted\n        policyVersion\n        updatedAt\n      }\n    }\n  }\n": typeof types.ProfileDocument,
    "\n  query Provinces {\n    provinces {\n      code\n      name\n    }\n  }\n": typeof types.ProvincesDocument,
    "\n  query Wards($provinceCode: String!) {\n    wards(provinceCode: $provinceCode) {\n      code\n      name\n    }\n  }\n": typeof types.WardsDocument,
    "\n  mutation AddChild($input: ChildInput!) {\n    addChild(input: $input) {\n      child {\n        ...ChildFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n": typeof types.AddChildDocument,
    "\n  mutation UpdateChild($id: ID!, $input: ChildInput!) {\n    updateChild(id: $id, input: $input) {\n      child {\n        ...ChildFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n": typeof types.UpdateChildDocument,
    "\n  mutation RemoveChild($id: ID!) {\n    removeChild(id: $id) {\n      removedChildId\n      userErrors {\n        code\n      }\n    }\n  }\n": typeof types.RemoveChildDocument,
    "\n  mutation AddAddress($input: AddressInput!) {\n    addAddress(input: $input) {\n      address {\n        ...AddressFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n": typeof types.AddAddressDocument,
    "\n  mutation UpdateAddress($id: ID!, $input: AddressInput!) {\n    updateAddress(id: $id, input: $input) {\n      address {\n        ...AddressFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n": typeof types.UpdateAddressDocument,
    "\n  mutation RemoveAddress($id: ID!) {\n    removeAddress(id: $id) {\n      removedAddressId\n      userErrors {\n        code\n      }\n    }\n  }\n": typeof types.RemoveAddressDocument,
    "\n  mutation SetDefaultAddress($id: ID!) {\n    setDefaultAddress(id: $id) {\n      address {\n        ...AddressFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n": typeof types.SetDefaultAddressDocument,
    "\n  mutation UpdateNotificationPreferences($preferences: [NotificationPreferenceInput!]!) {\n    updateNotificationPreferences(preferences: $preferences) {\n      preferences {\n        topic\n        enabled\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n": typeof types.UpdateNotificationPreferencesDocument,
    "\n  mutation SetConsent($purpose: ConsentPurpose!, $granted: Boolean!, $policyVersion: String!) {\n    setConsent(purpose: $purpose, granted: $granted, policyVersion: $policyVersion) {\n      consent {\n        purpose\n        granted\n        policyVersion\n        updatedAt\n      }\n      childrenDeleted\n      userErrors {\n        code\n      }\n    }\n  }\n": typeof types.SetConsentDocument,
    "\n  mutation RequestAccountDeletionOtp {\n    requestAccountDeletionOtp {\n      requestId\n      userErrors {\n        code\n      }\n    }\n  }\n": typeof types.RequestAccountDeletionOtpDocument,
    "\n  mutation DeleteAccount($requestId: String!, $otp: String!) {\n    deleteAccount(requestId: $requestId, otp: $otp) {\n      ok\n      userErrors {\n        code\n      }\n    }\n  }\n": typeof types.DeleteAccountDocument,
    "\n  fragment CartFields on Cart {\n    lines {\n      skuId\n      qty\n      unitPriceSeen\n      unitPrice\n      availableQty\n      buyable\n      product(locale: $locale) {\n        name\n        slug\n        brand {\n          name\n        }\n        ageMinMonths\n        ageMaxMonths\n        skus {\n          id\n          variantLabel\n        }\n      }\n    }\n  }\n": typeof types.CartFieldsFragmentDoc,
    "\n  query Cart($locale: Locale!) {\n    viewer {\n      cart {\n        ...CartFields\n      }\n    }\n  }\n": typeof types.CartDocument,
    "\n  mutation AddToCart($skuId: ID!, $qty: Int!, $expectedUnitPrice: Int64!, $locale: Locale!) {\n    addToCart(skuId: $skuId, qty: $qty, expectedUnitPrice: $expectedUnitPrice) {\n      cart {\n        ...CartFields\n      }\n      userErrors {\n        code\n        currentPrice\n        availableQty\n      }\n    }\n  }\n": typeof types.AddToCartDocument,
    "\n  mutation SetCartItemQty($skuId: ID!, $qty: Int!, $expectedUnitPrice: Int64!, $locale: Locale!) {\n    setCartItemQty(skuId: $skuId, qty: $qty, expectedUnitPrice: $expectedUnitPrice) {\n      cart {\n        ...CartFields\n      }\n      userErrors {\n        code\n        currentPrice\n        availableQty\n      }\n    }\n  }\n": typeof types.SetCartItemQtyDocument,
    "\n  mutation RemoveCartItem($skuId: ID!, $locale: Locale!) {\n    removeCartItem(skuId: $skuId) {\n      cart {\n        ...CartFields\n      }\n      userErrors {\n        code\n        currentPrice\n        availableQty\n      }\n    }\n  }\n": typeof types.RemoveCartItemDocument,
    "\n  mutation MergeCart($guestCartId: ID!, $lines: [GuestCartLineInput!]!, $locale: Locale!) {\n    mergeCart(guestCartId: $guestCartId, lines: $lines) {\n      cart {\n        ...CartFields\n      }\n      alreadyMerged\n      notes {\n        skuId\n        outcome\n      }\n    }\n  }\n": typeof types.MergeCartDocument,
    "\n  query Wishlist($locale: Locale!) {\n    viewer {\n      wishlist(locale: $locale) {\n        ...ProductCard\n      }\n    }\n  }\n": typeof types.WishlistDocument,
    "\n  mutation AddToWishlist($productId: ID!) {\n    addToWishlist(productId: $productId) {\n      inWishlist\n      userErrors {\n        code\n      }\n    }\n  }\n": typeof types.AddToWishlistDocument,
    "\n  mutation RemoveFromWishlist($productId: ID!) {\n    removeFromWishlist(productId: $productId) {\n      inWishlist\n    }\n  }\n": typeof types.RemoveFromWishlistDocument,
    "\n  mutation CreateOrder($input: CreateOrderInput!) {\n    createOrder(input: $input) {\n      order {\n        id\n        orderNumber\n        status\n      }\n      paymentRedirectUrl\n      userErrors {\n        code\n        skuId\n        currentPrice\n      }\n    }\n  }\n": typeof types.CreateOrderDocument,
    "\n  query MyOrders($first: Int!, $after: String) {\n    viewer {\n      loyalty {\n        points\n      }\n      orders(first: $first, after: $after) {\n        nodes {\n          id\n          orderNumber\n          status\n          total\n          placedAt\n          lines {\n            productName\n            qty\n          }\n        }\n        pageInfo {\n          hasNextPage\n          endCursor\n        }\n      }\n    }\n  }\n": typeof types.MyOrdersDocument,
};
const documents: Documents = {
    "\n  fragment ProductCard on Product {\n    id\n    name\n    slug\n    listingPrice\n    brand {\n      name\n    }\n    ageMinMonths\n    ageMaxMonths\n    isVietnamese\n    images\n    skus {\n      id\n      isActive\n      price\n    }\n  }\n": types.ProductCardFragmentDoc,
    "\n  query Home($locale: Locale!) {\n    products(locale: $locale, first: 12) {\n      nodes {\n        ...ProductCard\n      }\n    }\n    categories(locale: $locale) {\n      id\n      parentId\n      name\n      slug\n    }\n  }\n": types.HomeDocument,
    "\n  query RatingSummary {\n    ratingSummary {\n      average\n      count\n    }\n  }\n": types.RatingSummaryDocument,
    "\n  query Categories($locale: Locale!) {\n    categories(locale: $locale) {\n      id\n      parentId\n      name\n      slug\n    }\n  }\n": types.CategoriesDocument,
    "\n  query Catalog(\n    $locale: Locale!\n    $first: Int!\n    $after: String\n    $categoryId: ID\n    $filter: ProductFilter\n  ) {\n    products(\n      locale: $locale\n      first: $first\n      after: $after\n      categoryId: $categoryId\n      filter: $filter\n    ) {\n      nodes {\n        ...ProductCard\n      }\n      pageInfo {\n        hasNextPage\n        endCursor\n      }\n    }\n  }\n": types.CatalogDocument,
    "\n  query Product($slug: String!, $locale: Locale!) {\n    product(slug: $slug, locale: $locale) {\n      id\n      name\n      slug\n      slugs {\n        locale\n        slug\n      }\n      description\n      listingPrice\n      brand {\n        name\n      }\n      ageMinMonths\n      ageMaxMonths\n      isVietnamese\n      isOrganic\n      isBpaFree\n      images\n      category {\n        id\n        name\n        slug\n      }\n      skus {\n        id\n        code\n        variantLabel\n        isActive\n        price\n      }\n    }\n  }\n": types.ProductDocument,
    "\n  query Search($locale: Locale!, $query: String!) {\n    search(locale: $locale, query: $query) {\n      nodes {\n        ...ProductCard\n      }\n    }\n  }\n": types.SearchDocument,
    "\n  fragment ArticleCard on Article {\n    id\n    slug\n    title\n    excerpt\n    tag {\n      slug\n      name\n    }\n    publishedAt\n    readMinutes\n  }\n": types.ArticleCardFragmentDoc,
    "\n  query Articles($locale: Locale!, $first: Int!, $after: String) {\n    articles(locale: $locale, first: $first, after: $after) {\n      nodes {\n        ...ArticleCard\n      }\n      pageInfo {\n        hasNextPage\n        endCursor\n      }\n    }\n  }\n": types.ArticlesDocument,
    "\n  query Article($slug: String!, $locale: Locale!) {\n    article(slug: $slug, locale: $locale) {\n      ...ArticleCard\n      locale\n      slugs {\n        locale\n        slug\n      }\n      blocks {\n        type\n        text\n        items {\n          title\n          text\n        }\n      }\n      author {\n        name\n        role\n      }\n    }\n  }\n": types.ArticleDocument,
    "\n  query SitemapProducts($locale: Locale!, $first: Int!, $after: String) {\n    products(locale: $locale, first: $first, after: $after) {\n      nodes {\n        slug\n      }\n      pageInfo {\n        hasNextPage\n        endCursor\n      }\n    }\n  }\n": types.SitemapProductsDocument,
    "\n  query Viewer {\n    viewer {\n      id\n    }\n  }\n": types.ViewerDocument,
    "\n  fragment ChildFields on Child {\n    id\n    nickname\n    birthMonth\n    gender\n  }\n": types.ChildFieldsFragmentDoc,
    "\n  fragment AddressFields on Address {\n    id\n    label\n    recipientName\n    phone\n    provinceCode\n    wardCode\n    streetLine\n    isDefault\n  }\n": types.AddressFieldsFragmentDoc,
    "\n  query Profile {\n    viewer {\n      id\n      phone\n      children {\n        ...ChildFields\n      }\n      addresses {\n        ...AddressFields\n      }\n      notificationPreferences {\n        topic\n        enabled\n      }\n      consents {\n        purpose\n        granted\n        policyVersion\n        updatedAt\n      }\n    }\n  }\n": types.ProfileDocument,
    "\n  query Provinces {\n    provinces {\n      code\n      name\n    }\n  }\n": types.ProvincesDocument,
    "\n  query Wards($provinceCode: String!) {\n    wards(provinceCode: $provinceCode) {\n      code\n      name\n    }\n  }\n": types.WardsDocument,
    "\n  mutation AddChild($input: ChildInput!) {\n    addChild(input: $input) {\n      child {\n        ...ChildFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n": types.AddChildDocument,
    "\n  mutation UpdateChild($id: ID!, $input: ChildInput!) {\n    updateChild(id: $id, input: $input) {\n      child {\n        ...ChildFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n": types.UpdateChildDocument,
    "\n  mutation RemoveChild($id: ID!) {\n    removeChild(id: $id) {\n      removedChildId\n      userErrors {\n        code\n      }\n    }\n  }\n": types.RemoveChildDocument,
    "\n  mutation AddAddress($input: AddressInput!) {\n    addAddress(input: $input) {\n      address {\n        ...AddressFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n": types.AddAddressDocument,
    "\n  mutation UpdateAddress($id: ID!, $input: AddressInput!) {\n    updateAddress(id: $id, input: $input) {\n      address {\n        ...AddressFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n": types.UpdateAddressDocument,
    "\n  mutation RemoveAddress($id: ID!) {\n    removeAddress(id: $id) {\n      removedAddressId\n      userErrors {\n        code\n      }\n    }\n  }\n": types.RemoveAddressDocument,
    "\n  mutation SetDefaultAddress($id: ID!) {\n    setDefaultAddress(id: $id) {\n      address {\n        ...AddressFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n": types.SetDefaultAddressDocument,
    "\n  mutation UpdateNotificationPreferences($preferences: [NotificationPreferenceInput!]!) {\n    updateNotificationPreferences(preferences: $preferences) {\n      preferences {\n        topic\n        enabled\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n": types.UpdateNotificationPreferencesDocument,
    "\n  mutation SetConsent($purpose: ConsentPurpose!, $granted: Boolean!, $policyVersion: String!) {\n    setConsent(purpose: $purpose, granted: $granted, policyVersion: $policyVersion) {\n      consent {\n        purpose\n        granted\n        policyVersion\n        updatedAt\n      }\n      childrenDeleted\n      userErrors {\n        code\n      }\n    }\n  }\n": types.SetConsentDocument,
    "\n  mutation RequestAccountDeletionOtp {\n    requestAccountDeletionOtp {\n      requestId\n      userErrors {\n        code\n      }\n    }\n  }\n": types.RequestAccountDeletionOtpDocument,
    "\n  mutation DeleteAccount($requestId: String!, $otp: String!) {\n    deleteAccount(requestId: $requestId, otp: $otp) {\n      ok\n      userErrors {\n        code\n      }\n    }\n  }\n": types.DeleteAccountDocument,
    "\n  fragment CartFields on Cart {\n    lines {\n      skuId\n      qty\n      unitPriceSeen\n      unitPrice\n      availableQty\n      buyable\n      product(locale: $locale) {\n        name\n        slug\n        brand {\n          name\n        }\n        ageMinMonths\n        ageMaxMonths\n        skus {\n          id\n          variantLabel\n        }\n      }\n    }\n  }\n": types.CartFieldsFragmentDoc,
    "\n  query Cart($locale: Locale!) {\n    viewer {\n      cart {\n        ...CartFields\n      }\n    }\n  }\n": types.CartDocument,
    "\n  mutation AddToCart($skuId: ID!, $qty: Int!, $expectedUnitPrice: Int64!, $locale: Locale!) {\n    addToCart(skuId: $skuId, qty: $qty, expectedUnitPrice: $expectedUnitPrice) {\n      cart {\n        ...CartFields\n      }\n      userErrors {\n        code\n        currentPrice\n        availableQty\n      }\n    }\n  }\n": types.AddToCartDocument,
    "\n  mutation SetCartItemQty($skuId: ID!, $qty: Int!, $expectedUnitPrice: Int64!, $locale: Locale!) {\n    setCartItemQty(skuId: $skuId, qty: $qty, expectedUnitPrice: $expectedUnitPrice) {\n      cart {\n        ...CartFields\n      }\n      userErrors {\n        code\n        currentPrice\n        availableQty\n      }\n    }\n  }\n": types.SetCartItemQtyDocument,
    "\n  mutation RemoveCartItem($skuId: ID!, $locale: Locale!) {\n    removeCartItem(skuId: $skuId) {\n      cart {\n        ...CartFields\n      }\n      userErrors {\n        code\n        currentPrice\n        availableQty\n      }\n    }\n  }\n": types.RemoveCartItemDocument,
    "\n  mutation MergeCart($guestCartId: ID!, $lines: [GuestCartLineInput!]!, $locale: Locale!) {\n    mergeCart(guestCartId: $guestCartId, lines: $lines) {\n      cart {\n        ...CartFields\n      }\n      alreadyMerged\n      notes {\n        skuId\n        outcome\n      }\n    }\n  }\n": types.MergeCartDocument,
    "\n  query Wishlist($locale: Locale!) {\n    viewer {\n      wishlist(locale: $locale) {\n        ...ProductCard\n      }\n    }\n  }\n": types.WishlistDocument,
    "\n  mutation AddToWishlist($productId: ID!) {\n    addToWishlist(productId: $productId) {\n      inWishlist\n      userErrors {\n        code\n      }\n    }\n  }\n": types.AddToWishlistDocument,
    "\n  mutation RemoveFromWishlist($productId: ID!) {\n    removeFromWishlist(productId: $productId) {\n      inWishlist\n    }\n  }\n": types.RemoveFromWishlistDocument,
    "\n  mutation CreateOrder($input: CreateOrderInput!) {\n    createOrder(input: $input) {\n      order {\n        id\n        orderNumber\n        status\n      }\n      paymentRedirectUrl\n      userErrors {\n        code\n        skuId\n        currentPrice\n      }\n    }\n  }\n": types.CreateOrderDocument,
    "\n  query MyOrders($first: Int!, $after: String) {\n    viewer {\n      loyalty {\n        points\n      }\n      orders(first: $first, after: $after) {\n        nodes {\n          id\n          orderNumber\n          status\n          total\n          placedAt\n          lines {\n            productName\n            qty\n          }\n        }\n        pageInfo {\n          hasNextPage\n          endCursor\n        }\n      }\n    }\n  }\n": types.MyOrdersDocument,
};

/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  fragment ProductCard on Product {\n    id\n    name\n    slug\n    listingPrice\n    brand {\n      name\n    }\n    ageMinMonths\n    ageMaxMonths\n    isVietnamese\n    images\n    skus {\n      id\n      isActive\n      price\n    }\n  }\n"): typeof import('./graphql').ProductCardFragmentDoc;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Home($locale: Locale!) {\n    products(locale: $locale, first: 12) {\n      nodes {\n        ...ProductCard\n      }\n    }\n    categories(locale: $locale) {\n      id\n      parentId\n      name\n      slug\n    }\n  }\n"): typeof import('./graphql').HomeDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query RatingSummary {\n    ratingSummary {\n      average\n      count\n    }\n  }\n"): typeof import('./graphql').RatingSummaryDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Categories($locale: Locale!) {\n    categories(locale: $locale) {\n      id\n      parentId\n      name\n      slug\n    }\n  }\n"): typeof import('./graphql').CategoriesDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Catalog(\n    $locale: Locale!\n    $first: Int!\n    $after: String\n    $categoryId: ID\n    $filter: ProductFilter\n  ) {\n    products(\n      locale: $locale\n      first: $first\n      after: $after\n      categoryId: $categoryId\n      filter: $filter\n    ) {\n      nodes {\n        ...ProductCard\n      }\n      pageInfo {\n        hasNextPage\n        endCursor\n      }\n    }\n  }\n"): typeof import('./graphql').CatalogDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Product($slug: String!, $locale: Locale!) {\n    product(slug: $slug, locale: $locale) {\n      id\n      name\n      slug\n      slugs {\n        locale\n        slug\n      }\n      description\n      listingPrice\n      brand {\n        name\n      }\n      ageMinMonths\n      ageMaxMonths\n      isVietnamese\n      isOrganic\n      isBpaFree\n      images\n      category {\n        id\n        name\n        slug\n      }\n      skus {\n        id\n        code\n        variantLabel\n        isActive\n        price\n      }\n    }\n  }\n"): typeof import('./graphql').ProductDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Search($locale: Locale!, $query: String!) {\n    search(locale: $locale, query: $query) {\n      nodes {\n        ...ProductCard\n      }\n    }\n  }\n"): typeof import('./graphql').SearchDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  fragment ArticleCard on Article {\n    id\n    slug\n    title\n    excerpt\n    tag {\n      slug\n      name\n    }\n    publishedAt\n    readMinutes\n  }\n"): typeof import('./graphql').ArticleCardFragmentDoc;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Articles($locale: Locale!, $first: Int!, $after: String) {\n    articles(locale: $locale, first: $first, after: $after) {\n      nodes {\n        ...ArticleCard\n      }\n      pageInfo {\n        hasNextPage\n        endCursor\n      }\n    }\n  }\n"): typeof import('./graphql').ArticlesDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Article($slug: String!, $locale: Locale!) {\n    article(slug: $slug, locale: $locale) {\n      ...ArticleCard\n      locale\n      slugs {\n        locale\n        slug\n      }\n      blocks {\n        type\n        text\n        items {\n          title\n          text\n        }\n      }\n      author {\n        name\n        role\n      }\n    }\n  }\n"): typeof import('./graphql').ArticleDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query SitemapProducts($locale: Locale!, $first: Int!, $after: String) {\n    products(locale: $locale, first: $first, after: $after) {\n      nodes {\n        slug\n      }\n      pageInfo {\n        hasNextPage\n        endCursor\n      }\n    }\n  }\n"): typeof import('./graphql').SitemapProductsDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Viewer {\n    viewer {\n      id\n    }\n  }\n"): typeof import('./graphql').ViewerDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  fragment ChildFields on Child {\n    id\n    nickname\n    birthMonth\n    gender\n  }\n"): typeof import('./graphql').ChildFieldsFragmentDoc;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  fragment AddressFields on Address {\n    id\n    label\n    recipientName\n    phone\n    provinceCode\n    wardCode\n    streetLine\n    isDefault\n  }\n"): typeof import('./graphql').AddressFieldsFragmentDoc;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Profile {\n    viewer {\n      id\n      phone\n      children {\n        ...ChildFields\n      }\n      addresses {\n        ...AddressFields\n      }\n      notificationPreferences {\n        topic\n        enabled\n      }\n      consents {\n        purpose\n        granted\n        policyVersion\n        updatedAt\n      }\n    }\n  }\n"): typeof import('./graphql').ProfileDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Provinces {\n    provinces {\n      code\n      name\n    }\n  }\n"): typeof import('./graphql').ProvincesDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Wards($provinceCode: String!) {\n    wards(provinceCode: $provinceCode) {\n      code\n      name\n    }\n  }\n"): typeof import('./graphql').WardsDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation AddChild($input: ChildInput!) {\n    addChild(input: $input) {\n      child {\n        ...ChildFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n"): typeof import('./graphql').AddChildDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation UpdateChild($id: ID!, $input: ChildInput!) {\n    updateChild(id: $id, input: $input) {\n      child {\n        ...ChildFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n"): typeof import('./graphql').UpdateChildDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation RemoveChild($id: ID!) {\n    removeChild(id: $id) {\n      removedChildId\n      userErrors {\n        code\n      }\n    }\n  }\n"): typeof import('./graphql').RemoveChildDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation AddAddress($input: AddressInput!) {\n    addAddress(input: $input) {\n      address {\n        ...AddressFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n"): typeof import('./graphql').AddAddressDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation UpdateAddress($id: ID!, $input: AddressInput!) {\n    updateAddress(id: $id, input: $input) {\n      address {\n        ...AddressFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n"): typeof import('./graphql').UpdateAddressDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation RemoveAddress($id: ID!) {\n    removeAddress(id: $id) {\n      removedAddressId\n      userErrors {\n        code\n      }\n    }\n  }\n"): typeof import('./graphql').RemoveAddressDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation SetDefaultAddress($id: ID!) {\n    setDefaultAddress(id: $id) {\n      address {\n        ...AddressFields\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n"): typeof import('./graphql').SetDefaultAddressDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation UpdateNotificationPreferences($preferences: [NotificationPreferenceInput!]!) {\n    updateNotificationPreferences(preferences: $preferences) {\n      preferences {\n        topic\n        enabled\n      }\n      userErrors {\n        code\n      }\n    }\n  }\n"): typeof import('./graphql').UpdateNotificationPreferencesDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation SetConsent($purpose: ConsentPurpose!, $granted: Boolean!, $policyVersion: String!) {\n    setConsent(purpose: $purpose, granted: $granted, policyVersion: $policyVersion) {\n      consent {\n        purpose\n        granted\n        policyVersion\n        updatedAt\n      }\n      childrenDeleted\n      userErrors {\n        code\n      }\n    }\n  }\n"): typeof import('./graphql').SetConsentDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation RequestAccountDeletionOtp {\n    requestAccountDeletionOtp {\n      requestId\n      userErrors {\n        code\n      }\n    }\n  }\n"): typeof import('./graphql').RequestAccountDeletionOtpDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation DeleteAccount($requestId: String!, $otp: String!) {\n    deleteAccount(requestId: $requestId, otp: $otp) {\n      ok\n      userErrors {\n        code\n      }\n    }\n  }\n"): typeof import('./graphql').DeleteAccountDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  fragment CartFields on Cart {\n    lines {\n      skuId\n      qty\n      unitPriceSeen\n      unitPrice\n      availableQty\n      buyable\n      product(locale: $locale) {\n        name\n        slug\n        brand {\n          name\n        }\n        ageMinMonths\n        ageMaxMonths\n        skus {\n          id\n          variantLabel\n        }\n      }\n    }\n  }\n"): typeof import('./graphql').CartFieldsFragmentDoc;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Cart($locale: Locale!) {\n    viewer {\n      cart {\n        ...CartFields\n      }\n    }\n  }\n"): typeof import('./graphql').CartDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation AddToCart($skuId: ID!, $qty: Int!, $expectedUnitPrice: Int64!, $locale: Locale!) {\n    addToCart(skuId: $skuId, qty: $qty, expectedUnitPrice: $expectedUnitPrice) {\n      cart {\n        ...CartFields\n      }\n      userErrors {\n        code\n        currentPrice\n        availableQty\n      }\n    }\n  }\n"): typeof import('./graphql').AddToCartDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation SetCartItemQty($skuId: ID!, $qty: Int!, $expectedUnitPrice: Int64!, $locale: Locale!) {\n    setCartItemQty(skuId: $skuId, qty: $qty, expectedUnitPrice: $expectedUnitPrice) {\n      cart {\n        ...CartFields\n      }\n      userErrors {\n        code\n        currentPrice\n        availableQty\n      }\n    }\n  }\n"): typeof import('./graphql').SetCartItemQtyDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation RemoveCartItem($skuId: ID!, $locale: Locale!) {\n    removeCartItem(skuId: $skuId) {\n      cart {\n        ...CartFields\n      }\n      userErrors {\n        code\n        currentPrice\n        availableQty\n      }\n    }\n  }\n"): typeof import('./graphql').RemoveCartItemDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation MergeCart($guestCartId: ID!, $lines: [GuestCartLineInput!]!, $locale: Locale!) {\n    mergeCart(guestCartId: $guestCartId, lines: $lines) {\n      cart {\n        ...CartFields\n      }\n      alreadyMerged\n      notes {\n        skuId\n        outcome\n      }\n    }\n  }\n"): typeof import('./graphql').MergeCartDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query Wishlist($locale: Locale!) {\n    viewer {\n      wishlist(locale: $locale) {\n        ...ProductCard\n      }\n    }\n  }\n"): typeof import('./graphql').WishlistDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation AddToWishlist($productId: ID!) {\n    addToWishlist(productId: $productId) {\n      inWishlist\n      userErrors {\n        code\n      }\n    }\n  }\n"): typeof import('./graphql').AddToWishlistDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation RemoveFromWishlist($productId: ID!) {\n    removeFromWishlist(productId: $productId) {\n      inWishlist\n    }\n  }\n"): typeof import('./graphql').RemoveFromWishlistDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  mutation CreateOrder($input: CreateOrderInput!) {\n    createOrder(input: $input) {\n      order {\n        id\n        orderNumber\n        status\n      }\n      paymentRedirectUrl\n      userErrors {\n        code\n        skuId\n        currentPrice\n      }\n    }\n  }\n"): typeof import('./graphql').CreateOrderDocument;
/**
 * The graphql function is used to parse GraphQL queries into a document that can be used by GraphQL clients.
 */
export function graphql(source: "\n  query MyOrders($first: Int!, $after: String) {\n    viewer {\n      loyalty {\n        points\n      }\n      orders(first: $first, after: $after) {\n        nodes {\n          id\n          orderNumber\n          status\n          total\n          placedAt\n          lines {\n            productName\n            qty\n          }\n        }\n        pageInfo {\n          hasNextPage\n          endCursor\n        }\n      }\n    }\n  }\n"): typeof import('./graphql').MyOrdersDocument;


export function graphql(source: string) {
  return (documents as any)[source] ?? {};
}
