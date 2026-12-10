import type { Product } from "@/types/product";
import { ProductCard } from "./ProductCard";

interface ProductGridProps {
  products: Product[];
}

/** Columns follow the width the grid gets, not the screen: two under 576px, three up to 768px, then four (the catalog's sidebar takes part of the screen). */
export function ProductGrid({ products }: ProductGridProps) {
  return (
    <div className="@container">
      <div className="grid grid-cols-2 gap-3 @xl:grid-cols-3 @xl:gap-4 @3xl:grid-cols-4 @3xl:gap-5">
        {products.map((product) => (
          <ProductCard key={product.id} product={product} />
        ))}
      </div>
    </div>
  );
}
