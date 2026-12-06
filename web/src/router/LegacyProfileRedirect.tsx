import { Navigate, useLocation } from "react-router-dom";
import { ROUTES, withCollectionCreator } from "./routes";

/** Old author links now land on the one notebook's Home. */
export const LegacyProfileRedirect = () => {
  const location = useLocation();
  return <Navigate to={{ pathname: ROUTES.HOME, search: withCollectionCreator(location.search), hash: location.hash }} replace />;
};
