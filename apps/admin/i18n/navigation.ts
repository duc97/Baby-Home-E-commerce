import { createNavigation } from "next-intl/navigation";
import { routing } from "./routing";

// Every internal link imports Link from here, never next/link: it keeps the current locale prefix.
export const { Link, redirect, usePathname, useRouter } = createNavigation(routing);
