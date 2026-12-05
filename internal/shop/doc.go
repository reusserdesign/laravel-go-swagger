// Package shop is an application's handlers and models with annotation
// comments, which the package's tests document.
//
// @title Shop API
// @version 2.0
// @description The shop's API.
// @contact.name Shop Support
// @contact.email support@example.com
// @license.name MIT
// @server L5_SWAGGER_CONST_HOST The shop
// @tag.name orders
// @tag.description Orders placed in the shop
//
// @securityDefinitions.apikey Token
// @in header
// @name Authorization
// @description A personal access token
//
// @securityDefinitions.oauth2.authorizationCode Passport
// @authorizationUrl https://shop.test/oauth/authorize
// @tokenUrl https://shop.test/oauth/token
// @scope.orders:read Read your orders
package shop
