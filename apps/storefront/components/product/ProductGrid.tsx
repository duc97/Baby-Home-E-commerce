import type { Product } from "@/types/product";
import { ProductCard } from "./ProductCard";

interface ProductGridProps {
  products: Product[];
}

/** Same grid-template-columns as _prototype's `.grid-products` — plain CSS
 * Grid auto-fill, so the 1440px/360px reflow behavior is identical without
 * any media query or JS. */
export function ProductGrid({ products }: ProductGridProps) {
  return (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(250px,1fr))] gap-6">
      {products.map((product) => (
        <ProductCard key={product.id} product={product} />
      ))}
    </div>
  );
}
