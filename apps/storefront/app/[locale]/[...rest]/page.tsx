import { notFound } from "next/navigation";

// Any URL no route matches: the locale's 404 page (with header and footer), not the bare default.
export default function NotFoundCatchAll() {
  notFound();
}
