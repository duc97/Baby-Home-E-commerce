import Image from "next/image";
import { PlaceholderImage } from "./PlaceholderImage";

interface ProductImageProps {
  /** Absent while the product has no photo: the placeholder shows instead. */
  src?: string | null;
  alt: string;
  sizes: string;
  priority?: boolean;
}

/** A product photo filling its positioned parent. */
export function ProductImage({ src, alt, sizes, priority }: ProductImageProps) {
  if (!src) {
    return <PlaceholderImage label="Ảnh sản phẩm" className="absolute inset-0 rounded-none" />;
  }
  // shortcut: unoptimized, the file is shown as stored; route it through imgproxy (frontend-plan.html §4) once that runs.
  return (
    <Image
      src={src}
      alt={alt}
      fill
      sizes={sizes}
      priority={priority}
      unoptimized
      className="object-cover"
    />
  );
}
